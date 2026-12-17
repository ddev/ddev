---
search:
  boost: .2
---

# Buildkite Test Agent Setup

We are using [Buildkite](https://buildkite.com/ddev) for Windows and macOS testing. The build machines and `buildkite-agent` must be set up before use.

## Git Mirrors (all platforms)

Set `git-mirrors-path` in `buildkite-agent.cfg` on every agent. Buildkite keeps
a local bare mirror of the repository there, so a wiped or first-time build
directory does an incremental fetch from the mirror instead of a fresh clone
against GitHub — this avoids the exposure to transient network failures that
a full clone has. See [Buildkite's Git mirrors docs](https://buildkite.com/docs/agent/self-hosted/configure/git-mirrors).

`buildkite-agent.cfg` doesn't expand `$HOME`-style variables, only a leading
`~`. Point `git-mirrors-path` at a sibling of that agent's own `build-path`,
matching whichever form (`~` or absolute) `build-path` already uses. To check
or fix an existing agent, run the matching one-liner below (idempotent — safe
to run again) and restart the agent afterward:

* macOS/Pi, `build-path="~/tmp/buildkite-agent/builds"`:

    ```bash
    CFG=/usr/local/etc/buildkite-agent/buildkite-agent.cfg; [ -f "$CFG" ] || CFG=/opt/homebrew/etc/buildkite-agent/buildkite-agent.cfg
    grep -q '^git-mirrors-path=' "$CFG" || echo 'git-mirrors-path="~/tmp/buildkite-agent/git-mirrors"' | sudo tee -a "$CFG"
    launchctl kickstart -k gui/$(id -u)/com.ddev.buildkite-agent   # or, before the bash wrapper: brew services restart buildkite-agent@4
    ```

* Linux/WSL2 package default, `build-path="/var/lib/buildkite-agent/builds"`:

    ```bash
    grep -q '^git-mirrors-path=' /etc/buildkite-agent/buildkite-agent.cfg || echo 'git-mirrors-path="/var/lib/buildkite-agent/git-mirrors"' | sudo tee -a /etc/buildkite-agent/buildkite-agent.cfg
    sudo systemctl restart buildkite-agent
    ```

* Windows, `build-path=C:\Users\testbot\tmp\buildkite` (Git Bash):

    ```bash
    grep -q '^git-mirrors-path=' /c/buildkite-agent/buildkite-agent.cfg || echo 'git-mirrors-path="C:\Users\testbot\tmp\buildkite-git-mirrors"' >> /c/buildkite-agent/buildkite-agent.cfg
    nssm.exe restart buildkite-agent
    ```

  Windows agents provisioned with the package default `build-path=C:\buildkite-agent\builds`
  instead use `git-mirrors-path="C:\buildkite-agent\git-mirrors"` — check
  `build-path` in the file first.

## Weekly Reboot (all platforms)

Every test runner reboots itself about once a week, because long uptime causes test failures that a reboot fixes (see [#9126](https://github.com/ddev/ddev/issues/9126)). The agent's `disconnect-after-uptime=604800` setting makes it stop taking jobs after 7 days, finish its current job, and exit. Its `agent-shutdown` hook then reboots the machine if the host has been up more than 6 days, so a manual agent restart or a crash doesn't reboot a machine that just started. Auto-login and the agent's autostart bring it back.

To keep a runner from rebooting, for example while debugging on it, create `~/.no-auto-reboot` in the agent user's home directory (`%USERPROFILE%\.no-auto-reboot` on Windows).

Install the hooks and config by hand, not from the repository, since these agents run code from forked PRs. `wsl2-test-runner-setup.sh` sets this up on WSL2 runners (see [Both Docker Desktop/WSL2 and Docker-ce/WSL2](#both-docker-desktopwsl2-and-docker-cewsl2)).

### macOS

1. Add `disconnect-after-uptime=604800` to `/opt/homebrew/etc/buildkite-agent/buildkite-agent.cfg`.
2. Allow `testbot` to run only the reboot command without a password, using `sudo visudo -f /etc/sudoers.d/testbot-reboot`:

    ```text
    testbot ALL=(root) NOPASSWD: /sbin/shutdown -r now
    ```

    `sudo -n -l /sbin/shutdown -r now`, run as `testbot`, should print the command.

3. Create `/opt/homebrew/etc/buildkite-agent/hooks/agent-shutdown` and make it executable with `chmod +x`:

    ```bash
    #!/bin/bash
    # Reboot when the agent retires itself (disconnect-after-uptime), never after a quick restart.
    # See https://github.com/ddev/ddev/issues/9126. Create ~/.no-auto-reboot to disable.
    [ -f "$HOME/.no-auto-reboot" ] && exit 0
    boot=$(sysctl -n kern.boottime | awk -F'[ ,]' '{print $4}')
    if [ $(( $(date +%s) - boot )) -gt 518400 ]; then   # 6 days
      logger -t buildkite "agent retired after uptime limit; rebooting"
      sudo -n /sbin/shutdown -r now
    fi
    ```

4. Restart the agent while it has no job, with `launchctl kickstart -k gui/$(id -u)/com.ddev.buildkite-agent`, or `brew services restart buildkite-agent@4` on a runner that doesn't use the [Bash wrapper](#start-buildkite-agent-from-bash) yet. Its log should show `Agents will disconnect after 168h0m0s of uptime`.

### Traditional Windows

The agent service runs as `testbot`, which has the shutdown privilege without elevation.

1. Add `disconnect-after-uptime=604800` to `C:\buildkite-agent\buildkite-agent.cfg`.
2. Create `C:\buildkite-agent\hooks\agent-shutdown.ps1`. It logs each run to `C:\buildkite-agent\agent-shutdown.log`:

    ```powershell
    # Reboot when the agent retires itself (disconnect-after-uptime), never after a quick restart.
    # See https://github.com/ddev/ddev/issues/9126
    $log = "C:\buildkite-agent\agent-shutdown.log"
    $days = ((Get-Date) - (Get-CimInstance Win32_OperatingSystem).LastBootUpTime).TotalDays
    if (Test-Path "$env:USERPROFILE\.no-auto-reboot") {
      Add-Content $log "$(Get-Date -Format s) skipped: .no-auto-reboot present"
      exit 0
    }
    if ($days -gt 6) {
      Add-Content $log ("$(Get-Date -Format s) uptime {0:N1} days; rebooting" -f $days)
      shutdown.exe /r /t 30 /c "buildkite: weekly reboot"
    } else {
      Add-Content $log ("$(Get-Date -Format s) uptime {0:N1} days; not rebooting" -f $days)
    }
    ```

3. Restart the `buildkite-agent` service while it has no job. `agent-shutdown.log` should get a `not rebooting` line, and the agent log should show `Agents will disconnect after 168h0m0s of uptime`.

## Remote Access with Tailscale

Maintainers reach test runners with SSH and screen sharing over a dedicated
[Tailscale](https://tailscale.com/) tailnet. Chrome Remote Desktop stays set up
on the runners as a fallback until every runner has been moved over. The tailnet
carries only human access: `buildkite-agent` and the GitHub runners connect out
to their services as before and don't depend on it.

Runners are tagged `tag:ddev-runner`. The access policy lets the maintainers'
group connect to runners but not the reverse, because runners execute pull
request code.

### Access Policy

In the Tailscale admin console under
[**Access controls**](https://console.tailscale.com/admin/acls/file):

```jsonc
{
  "groups": {
    "group:ddev-admins": ["<github-username>@github"],
  },

  "tagOwners": {
    "tag:ddev-runner": ["group:ddev-admins"],
  },

  "grants": [
    {
      "src": ["group:ddev-admins"],
      "dst": ["tag:ddev-runner"],
      "ip":  ["tcp:22", "tcp:3389", "tcp:5900"],
    },
  ],

  "ssh": [
    {
      "action": "accept",
      "src":    ["group:ddev-admins"],
      "dst":    ["tag:ddev-runner"],
      "users":  ["autogroup:nonroot"],
    },
  ],
}
```

* A group member must be the login name exactly as the admin console **Users**
  page shows it. For a GitHub identity that is `<github-username>@github`, not
  an email address. An email address leaves the group empty, so no rule
  matches and the runner sees no peers.
* Use a group, not `autogroup:admin`, as the `ssh` rule source.
* The `ssh` block applies only to runners using Tailscale SSH (macOS). It has no
  effect on Windows.
* `ip` lists SSH (22), RDP for Windows (3389), and Screen Sharing for macOS
  (5900). The tailnet silently drops other ports, so a working SSH login
  doesn't show that the screen sharing port is allowed.
* The **Preview rules** tab shows what a policy allows before you save it.

### Joining as a Maintainer

Install [Tailscale](https://tailscale.com/download) and sign in with GitHub to
the runner tailnet, `ddev.org.github`, using the login listed in
`group:ddev-admins`.

On Linux, run `sudo systemctl enable --now tailscaled` first, because some
distributions, such as Arch, don't enable the service on install. Then sign in
with `sudo tailscale up --operator=$USER` so later `tailscale` commands and the
[`tailscale systray`](https://tailscale.com/docs/features/client/linux-systray)
tray app work without `sudo`. `tailscale login` instead starts a new profile
without the operator setting and fails with "checkprefs access denied".

### Joining a Runner

Save `tagOwners` before a runner advertises the tag, or the tag is silently
refused. Install [Tailscale](https://tailscale.com/download), then join the
tailnet and tag the device:

* macOS: `sudo tailscale up --ssh --advertise-tags=tag:ddev-runner`
* Windows, in admin PowerShell: `tailscale up --advertise-tags=tag:ddev-runner`
  (Tailscale SSH isn't supported on Windows)

"Tailscale SSH enabled, but access controls don't allow anyone to access this
device" means the policy doesn't match anyone yet; it clears once the policy is
correct.

With `--ssh`, Tailscale answers every SSH connection that arrives over the
tailnet, and the runner's own OpenSSH never sees it. A device that isn't tagged
`tag:ddev-runner` matches no `ssh` rule, so plain `ssh` fails along with
`tailscale ssh`, with "tailnet policy does not permit you to SSH to this node".
Tag the device, or run `tailscale set --ssh=false` to hand port 22 back to
OpenSSH.

To join without a browser login, create a reusable, pre-approved auth key with
`tag:ddev-runner` selected under **Settings** → **Keys** in the admin console,
then run `tailscale up --auth-key=<key>`, adding `--ssh` on macOS. A device
joined with a tagged key gets the tag without `--advertise-tags`. Tagged
devices have key expiry disabled, which unattended runners need. Treat the key
as a secret.

### macOS Runners

* SSH works through Tailscale SSH and through regular Remote Login (step 7 of
  [macOS setup](#macos-docker-desktop-test-agent-setup-apple-silicon)).
* For screen sharing, turn on Remote Management in **System Settings** →
  **General** → **Sharing**, then run
  [macos_screen_sharing.sh](scripts/macos_screen_sharing.sh) with `sudo` to give
  `testbot` every Remote Management privilege. Connect to `vnc://<runner-name>`
  with the built-in Screen Sharing app. Remote Management owns port 5900 and
  rejects a user without the Observe and Control privileges as if the password
  were wrong. `dscl . -read /Users/testbot naprivs` shows `-1073741569` when
  the user has every privilege.
* On Linux with KDE, connect with KRDC using `vnc`. It needs its optional
  `libvncserver` dependency; without it KRDC rejects every address with "The
  entered address does not have the required form".

### Windows Runners

RDP requires Windows Pro, Enterprise, or Education. In admin PowerShell, run
[windows_remote_access.ps1](scripts/windows_remote_access.ps1), which installs
the OpenSSH server, enables RDP, and adds SSH keys:

```powershell
.\windows_remote_access.ps1 -PublicKey '<public-key>'
```

* Keys go in `C:\ProgramData\ssh\administrators_authorized_keys`, because
  `sshd` ignores `~\.ssh\authorized_keys` for members of the Administrators
  group.
* Connect with Microsoft's Windows App using `<runner-name>` as the PC name.
  RDP takes over the console session and leaves it locked when you disconnect.
  On Linux with KDE, use KRDC with `rdp` and its optional `freerdp` dependency.
* Debug with `ssh -v` and the Event Viewer log under **Applications and
  Services Logs** → **OpenSSH** → **Operational**.
* Once key login works, set `PasswordAuthentication no` in
  `C:\ProgramData\ssh\sshd_config` and run `Restart-Service sshd`. Confirm a new
  session can still log in before closing the current one.

### Checking Access

From a maintainer's machine signed in to the runner tailnet (`tailscale switch
<account>` if you use more than one):

* `tailscale status` lists the runner, and the admin console **Machines** page
  shows it with `tag:ddev-runner`. If it lists only your own machine, your
  login isn't in `group:ddev-admins`, and `ssh` to a runner can't resolve its
  name or times out.
* `tailscale ping <runner-name>` reports a direct path. A path "via DERP" is
  relayed; it works but is slow for screen sharing.
* `ssh <user>@<runner-name>` logs in.
* [check_runner_access.sh](scripts/check_runner_access.sh)
  `<runner-name> macos|windows` checks each port. "No answer" means the access
  policy or the runner's firewall drops it; "refused" means nothing is
  listening on the runner.

### Runners with a Public IP

Joining the tailnet doesn't close ports already open on a public interface.
For a runner with a public IP:

1. Keep an out-of-band path, such as the hosting provider's console, in case of
   lockout.
2. Block inbound traffic on the public interface with the provider's firewall
   or `pf` on macOS, allowing 22 and 5900 only from the tailnet range
   `100.64.0.0/10`. The macOS application firewall works per application, so it
   isn't a substitute.
3. Allow SSH keys only, and turn off the legacy VNC password option on macOS.
4. From a machine outside the tailnet, `nmap -Pn <public-ip>` should show 22
   and 5900 closed or filtered.

## Windows Test Agent Setup

1. Create the user “testbot” on the machine. Use the password for `ddevtestbot@gmail.com`, available in 1Password.
2. In admin PowerShell, `wsl --install`.
3. (WSL2/Docker Desktop and traditional Windows only): Install either [Docker Desktop for Windows](https://docs.docker.com/desktop/release-notes/) (from the release notes page, which is best maintained) or [Rancher Desktop](https://rancherdesktop.io/). With Rancher Desktop, turn off Kubernetes. (Rancher Desktop on Windows appears to be too unreliable to use at this point in its history.)
4. In admin PowerShell, `Set-ExecutionPolicy -Scope "CurrentUser" -ExecutionPolicy "Unrestricted"`.
5. In admin PowerShell, download and run [windows_buildkite_start.ps1](scripts/windows_buildkite_start.ps1) with `curl <url> -O windows_buildkite_start.ps1`.
6. Install items as needed with `winget` as the testbot user. Everything but `mkcert` is only required for a traditional Windows test machine, which also needs `nc.exe` (netcat) on the `PATH`; it has no `winget` package. Don't use Chocolatey, which needs an administrator for upgrades that the unprivileged test jobs can't do. Don't install DDEV either: the test jobs build and use the DDEV under test.

    ```powershell
    winget install -e --accept-package-agreements --accept-source-agreements Git.Git jqlang.jq Oracle.MySQL GoLang.Go ezwinports.make FiloSottile.mkcert GnuWin32.Zip OpenJS.NodeJS.LTS Ngrok.Ngrok
    ```

7. After restart, in **administrative** Git Bash window, `Rename-Computer <testbot-win10(home|pro)-<description>-1` and then `export BUILDKITE_AGENT_TOKEN=<token>`.
8. (Traditional Windows test runner only): Download and run [windows_buildkite_setup.sh](scripts/windows_buildkite_setup.sh).
9. If using Rancher Desktop, adjust the /c/buildkite-agent/buildkite-agent.cfg file to set `rancher-desktop=true` in the tags instead of `docker-desktop`. If using Docker Desktop, set `docker-desktop=true`. While editing that file, also add `git-mirrors-path` (see [Git Mirrors](#git-mirrors-all-platforms)): `echo 'git-mirrors-path="C:\buildkite-agent\git-mirrors"' >> /c/buildkite-agent/buildkite-agent.cfg`.
10. (Traditional Windows test runner only): Download and run [windows_postinstall.sh](scripts/windows_postinstall.sh).
11. (Traditional Windows or Docker Desktop WSL2 Only) Launch Docker. It may require you to take further actions.
    * Check "Start Docker Desktop when you sign in" or the equivalent with Rancher Desktop.
    * Check "Add the *.docker.internal names to the host's /etc/hosts file"
    * Uncheck "SBOM Indexing"
    * Under "Resources" uncheck "Resource Saver" — **important**: Docker Desktop may re-enable this after a full restart. Verify it is unchecked after any Docker Desktop upgrade or manual restart. When Resource Saver is active, Docker Desktop pauses the Linux VM when no containers are running; `docker ps` and WSL2 integration fail until it is un-paused, causing spurious test failures.
12. After starting Docker Desktop or Rancher Desktop, set the correct Docker context in the Git Bash window with `docker context use desktop-linux` (Docker Desktop) or `docker context use default` (Rancher Desktop).
13. Set up [remote access with Tailscale](#remote-access-with-tailscale), including the [OpenSSH server](#windows-runners). As a fallback, log into Chrome with the user `ddevtestbot@gmail.com` and enable Chrome Remote Desktop.
14. (Traditional Windows test runner only): Enable `gd`, `fileinfo`, and `curl` extensions in `/c/tools/php*/php.ini`.
15. Set the “Sleep after time” setting in settings to never.
16. Install [winaero tweaker](https://winaero.com/request.php?1796) and “Enable user autologin checkbox”. Set up the machine to [automatically log in on boot](https://www.cnet.com/how-to/automatically-log-in-to-your-windows-10-pc/).  Then run netplwiz, provide the password for the main user, uncheck “require a password to log in”.
17. (Traditional Windows test runner only): Set the `buildkite-agent` service to run as the testbot user and use delayed start: Choose “Automatic, delayed start” and on the “Log On” tab in the services widget it must be set up to log in as the testbot user, so it inherits environment variables and home directory (and has testbot Git config, etc).
18. (Traditional Windows test runner only): `git config --global --add safe.directory '*'`.
19. (Traditional Windows test runner only): Manually run `testbot_maintenance.sh`, `curl -sL -O https://raw.githubusercontent.com/ddev/ddev/main/.buildkite/testbot_maintenance.sh && bash testbot_maintenance.sh`.
20. (Traditional Windows test runner only): Run `.buildkite/sanetestbot.sh` to check your work.
21. (Traditional Windows test runner only): Reboot the machine and do a test run. (On Windows, the machine name only takes effect on reboot.)
22. (Traditional Windows test runner only): Verify that `go`, `git-bash`, and `%USERPROFILE%\go\bin` are in the path.
23. In “Advanced Windows Update Settings” enable “Receive updates for other Microsoft products” to make sure you get WSL2 kernel upgrades. Make sure to run Windows Update to get the latest kernel.
24. Turn off the settings that cause the "windows experience" prompts after new upgrades:
![disable_windows_experience](../images/disable_windows_experience.png)
25. In PowerShell: `wsl.exe --update`. Watch for the elevation to complete, it may require elevation.
26. (Traditional Windows test runner only): Set up the [weekly reboot](#traditional-windows).

## Both Docker Desktop/WSL2 and Docker-ce/WSL2

The Ubuntu distro is set up by [wsl2-test-runner-setup.sh](scripts/wsl2-test-runner-setup.sh), which runs as root and asks no questions. It creates the `buildkite-agent` user, which is also the distro's default user, and installs Docker CE (for a docker-ce runner), Go, Node.js 22, Chrome's libraries for the Puppeteer perf tests, Homebrew with `gotestsum`, ngrok, DDEV, icinga2, and the Buildkite agent. It writes the agent config, including `git-mirrors-path` (see [Git Mirrors](#git-mirrors-all-platforms)), the `testbot=` tag, and the weekly reboot (`disconnect-after-uptime` and an `agent-shutdown` hook, see [#9126](https://github.com/ddev/ddev/issues/9126)). The script is safe to run again.

1. Stop Docker Desktop if it is running.
2. Set up [remote access with Tailscale](#remote-access-with-tailscale) on the Windows host. As a fallback, log into Chrome with the user `ddevtestbot@gmail.com` and enable Chrome Remote Desktop.
3. Windows Terminal should be installed. Set "Ubuntu" (or this distro) as the default and have it start on Windows startup. Enable "copy on select" in behaviors.
4. `nc.exe -L -p 9003` on Windows to trigger and allow Windows Defender.
5. For a docker-ce/WSL2 runner (`BUILDKITE_DOCKER_TYPE=wsl2` below), Mirrored Mode
   is normal: edit `~/.wslconfig` on Windows to add the WSL2 settings below. A
   Docker Desktop runner (`BUILDKITE_DOCKER_TYPE=dockerforwindows`) keeps the
   default NAT networking instead, so skip this step for it.

    ```
    [wsl2]
    networkingMode=Mirrored
    [experimental]
    hostAddressLoopback=true
    ```

    Don't add `sparseVhd=true`, see [Sparse WSL2 Disks](#sparse-wsl2-disks).

6. Configure mkcert's `CAROOT` on Windows, in PowerShell as the testbot user. The setup script reads it, so that `mkcert -install` in WSL2 installs the Windows CA into the Linux trust store instead of creating its own:

    ```powershell
    winget install -e FiloSottile.mkcert   # if not already installed
    mkcert -install
    setx CAROOT (mkcert -CAROOT)
    setx WSLENV "CAROOT/up"
    ```

7. Install Ubuntu without launching it. `wsl --install Ubuntu` installs the current LTS, Ubuntu 26.04, as the distro `Ubuntu`:

    ```powershell
    wsl --install Ubuntu --no-launch
    ```

    Don't open it interactively before the setup script has run. Its first launch asks for a username, and the setup script creates the user instead. The script then marks that first launch as done (`RunOOBE=0` in the distro's `Lxss` registry key), because while the prompt waits, every other `wsl -d Ubuntu`, including the `Start WSL2` task and Docker Desktop's integration, waits too, showing `Waiting for OOBE command to complete`.

8. Save [wsl2-test-runner-setup.sh](scripts/wsl2-test-runner-setup.sh) as `C:\Users\testbot\wsl2-test-runner-setup.sh` and run it, with the token from 1Password `BUILDKITE_AGENT_TOKEN`. `BUILDKITE_DOCKER_TYPE` is `wsl2` for a docker-ce runner, which gets the agent tag `os=wsl2-mirrored`, or `dockerforwindows` for a Docker Desktop runner, which gets `os=wsl2`. Optionally add `NGROK_TOKEN=<token>`, with the `NGROK_TOKEN` from the 1Password ngrok.com `nopaid` account, and `TESTBOT_HOSTNAME=<name>` when the distro's hostname should differ from the Windows computer name.

    ```powershell
    wsl -d Ubuntu -u root -e env BUILDKITE_DOCKER_TYPE=wsl2 BUILDKITE_AGENT_TOKEN=<token> bash /mnt/c/Users/testbot/wsl2-test-runner-setup.sh
    ```

    Because systemd doesn't pass `WSLENV` on to the agent, the script's `/etc/buildkite-agent/hooks/environment` reads `CAROOT` from the Windows registry for each job.

9. Set up [Icinga2 monitoring](#icinga2-monitoring-setup-for-wsl2-instances).
10. Reboot Windows. Auto-logon starts the distro and the agent: the `Start WSL2` scheduled task on a docker-ce runner, and Docker Desktop's integration on a Docker Desktop runner. With Docker Desktop, check that integration with `Ubuntu` is on.
11. In `~/workspace/ddev/.buildkite`, run `./testbot_maintenance.sh`.
12. In `~/workspace/ddev/.buildkite`, run `./sanetestbot.sh` to check your work.

### Replacing a Runner's Distro

To replace a runner's distro with a fresh one, for example after filesystem damage, run [wsl2-test-runner-rebuild.ps1](scripts/wsl2-test-runner-rebuild.ps1) on the Windows host. Pause the agent in Buildkite first, or wait until it has no job running. Put the script and [wsl2-test-runner-setup.sh](scripts/wsl2-test-runner-setup.sh) in `C:\Users\testbot`, then run it in an elevated PowerShell (an SSH session is elevated):

```powershell
powershell -ExecutionPolicy Bypass -File C:\Users\testbot\wsl2-test-runner-rebuild.ps1 -DockerType wsl2
```

Use `-DockerType dockerforwindows` on a Docker Desktop runner. The script:

1. Runs `wsl2-test-runner-setup.sh backup` in the old distro. The backup holds the agent config with its token, the `wsl.conf` hostname, the icinga2 node config and certificates, and ngrok's config. It works on a filesystem that has gone read-only.
2. Removes `sparseVhd` from `.wslconfig`, stops Docker Desktop, and runs `wsl --shutdown` and `wsl --unregister Ubuntu`.
3. Runs `wsl --install Ubuntu --no-launch`, then the setup script with the backup, which restores all of it. The log is in `C:\Users\testbot\wsl2-test-runner-setup.log`.
4. Reboots, which also gives the old disk's space back to `C:`.

Don't open the new distro, for example with `wsl -d Ubuntu`, until the script has finished: that starts Ubuntu's first-launch prompts, which hold up the setup. `wsl --install` can stop to enable the Virtual Machine Platform feature, which needs a reboot. If that happens, or the setup step fails, reboot or fix the cause and run the script again. It skips the steps it has already done. Afterwards the new agent connects under the same name. The old agent stays in Buildkite's list as disconnected.

## Windows Installer Test Distros

The Windows GUI installer tests run in their own dedicated Buildkite pipeline
(`windows-installer`, driven by `.buildkite/windows-installer.yml` +
`.buildkite/installer-test.sh`), separate from the traditional Windows suite.
Each matrix case is a parallel job that installs DDEV into a dedicated WSL2
distro using a specific Docker provider.

These tests need a **Windows-native** (`os=windows`) `buildkite-agent` — the same
kind of agent as the traditional Windows runner — because they drive `wsl.exe`,
`reg.exe`, and the installer `.exe`. The matrix spreads its jobs across all
available `os=windows` agents, so adding more such machines increases parallelism.

!!!warning "One `os=windows` agent per machine"
    An installer run mutates global Windows state (registry `CAROOT`/`WSLENV` and
    the machine-wide `mkcert` CA root). Two installer jobs must never run on the
    same machine at the same time. A Buildkite agent runs one job at a time, so
    running exactly **one** `os=windows` agent per physical machine guarantees
    this; the jobs then only overlap across separate machines.

The test does **not** create distros — it resets and reuses them. Provision the
six named instances **once per runner** (the normal install handles user
creation; complete first-run with the `testbot` user, which is the default user
the test harness expects):

```powershell
wsl --install Ubuntu       --name ddev-test-ubuntu-ce
wsl --install Ubuntu       --name ddev-test-ubuntu-desktop
wsl --install Ubuntu-24.04 --name ddev-test-ubuntu2404-ce
wsl --install Ubuntu-24.04 --name ddev-test-ubuntu2404-desktop
wsl --install Debian       --name ddev-test-debian-ce
wsl --install Debian       --name ddev-test-debian-desktop
```

For the `*-desktop` instances only, enable Docker Desktop's WSL integration for
that instance (Docker Desktop → Settings → Resources → WSL integration).
Otherwise the `docker-desktop` cases skip gracefully. The base distro names
above (`Ubuntu`, `Ubuntu-24.04`, `Debian`) must be available in the WSL catalog;
verify with `wsl -l -o`.

Remove `unattended-upgrades` from all test instances. Ubuntu 24.04 in particular
runs it on boot and holds the dpkg lock while the installer is trying to run
`apt-get`, causing intermittent failures. It serves no purpose in these
short-lived test distros:

```powershell
foreach ($d in @("ddev-test-ubuntu-ce","ddev-test-ubuntu-desktop","ddev-test-ubuntu2404-ce","ddev-test-ubuntu2404-desktop","ddev-test-debian-ce","ddev-test-debian-desktop")) {
    wsl -d $d -u root apt-get remove -y unattended-upgrades 2>$null
}
```

Install [wsl-fix-interop](https://github.com/rfay/wsl-fix-interop) in all test
instances and configure it to run on every distro boot. WSL interop (binfmt_misc)
loses its `WSLInterop` entry whenever `docker-ce` is removed — the package's
post-remove scripts clear binfmt_misc entries. Without it, any Windows `.exe`
called from within WSL fails with "Exec format error", causing `mkcert.exe`
failures and TLS test failures.

First install the script and sudoers entry:

```powershell
foreach ($d in @("ddev-test-ubuntu-ce","ddev-test-ubuntu-desktop","ddev-test-ubuntu2404-ce","ddev-test-ubuntu2404-desktop","ddev-test-debian-ce","ddev-test-debian-desktop")) {
    wsl -d $d -u root bash -c "cd /tmp && curl -fsSL https://raw.githubusercontent.com/rfay/wsl-fix-interop/main/wsl-fix-interop -o wsl-fix-interop && curl -fsSL https://raw.githubusercontent.com/rfay/wsl-fix-interop/main/install.sh -o install.sh && bash install.sh testbot"
}
```

Then wire it into `/etc/wsl.conf` in each distro so it re-registers automatically
on every distro boot (including after `docker-ce` removal clears binfmt_misc):

```powershell
foreach ($d in @("ddev-test-ubuntu-ce","ddev-test-ubuntu-desktop","ddev-test-ubuntu2404-ce","ddev-test-ubuntu2404-desktop","ddev-test-debian-ce","ddev-test-debian-desktop")) {
    wsl -d $d -u root bash -c "grep -q 'wsl-fix-interop' /etc/wsl.conf 2>/dev/null || printf '\n[boot]\ncommand = /usr/local/sbin/wsl-fix-interop\n' >> /etc/wsl.conf"
}
```

To run a single case manually (e.g. for debugging), select it by instance name,
which is also the Go subtest name:

```bash
make testwininstaller TESTARGS="-run TestWindowsInstallerWSL2/ddev-test-debian-ce"
```

### WSL2 install-script tests

The `ddev-windows-installer` pipeline also tests the manual WSL2 install
PowerShell scripts (`scripts/install_ddev_wsl2_docker_inside.ps1` and
`scripts/install_ddev_wsl2_docker_desktop.ps1`) against current Ubuntu, as the
`ps1-docker-inside` and `ps1-docker-desktop` matrix cases. These run only when a
ps1 script (or its test/plumbing) changes, plus on `main` and manual builds.

They **reuse the two Ubuntu instances** above — no extra provisioning. The
scripts now accept a `-Distro` parameter so the test passes the distro name
directly without changing the system default:

* `ps1-docker-inside` → `ddev-test-ubuntu-ce`, which must have Docker Desktop WSL
  integration **disabled** (the script aborts if `/mnt/wsl/docker-desktop`
  exists). This is the same state the docker-ce installer case wants.
* `ps1-docker-desktop` → `ddev-test-ubuntu-desktop`, which must have Docker
  Desktop running with WSL integration **enabled**.
* `mkcert.exe` must be on the Windows PATH (already installed with `winget` above).

Run one manually with:

```bash
make testwsl2scripts TESTARGS="-run TestWSL2InstallScripts/docker-inside"
```

## Icinga2 monitoring setup for WSL2 instances

1. Icinga Director web UI, configure the host on `monitor.ddev.com`, normally making a copy of an existing identical item.
2. Deploy the new host using Icinga Director.
3. `sudo icinga2 node wizard` to configure the agent, see [docs](https://icinga.com/docs/icinga-2/latest/doc/06-distributed-monitoring/#agentsatellite-setup-on-linux).

    ```
    buildkite-agent@tb-wsldd-16:~$ sudo icinga2 node wizard
    Welcome to the Icinga 2 Setup Wizard!

    We will guide you through all required configuration details.

    Please specify if this is an agent/satellite setup ('n' installs a master setup) [Y/n]:

    Starting the Agent/Satellite setup routine...

    Please specify the common name (CN) [tb-wsldd-16.localdomain]: tb-wsldd-16

    Please specify the parent endpoint(s) (master or satellite) where this node should connect to:
    Master/Satellite Common Name (CN from your master/satellite node): monitor.ddev.com

    Do you want to establish a connection to the parent node from this node? [Y/n]: y
    Please specify the master/satellite connection information:
    Master/Satellite endpoint host (IP address or FQDN): monitor.ddev.com
    Master/Satellite endpoint port [5665]:

    Add more master/satellite endpoints? [y/N]:
    Parent certificate information:

    Version:             3
    Subject:             CN = monitor.ddev.com
    Issuer:              CN = Icinga CA
    Valid From:          Feb 22 22:34:09 2026 GMT
    Valid Until:         Mar 26 22:34:09 2027 GMT
    Serial:              02:0e:20:7e:a1:a9:f0:b4:8d:07:63:49:46:fb:d7:90:29:fd:c4:bc

    Signature Algorithm: sha256WithRSAEncryption
    Subject Alt Names:   monitor.ddev.com
    Fingerprint:         4A 99 90 F6 F4 F7 F9 20 1B DD 9D 51 EE 86 50 C7 BB 38 09 9B B0 40 4A E0 52 C9 52 2D A1 B8 72 D5

    Is this information correct? [y/N]: y

    Please specify the request ticket generated on your Icinga 2 master (optional).
    (Hint: # icinga2 pki ticket --cn 'tb-wsldd-16'): c5b9fa649792abcde3941862a664be0fe8d126
    Please specify the API bind host/port (optional):
    Bind Host []:
    Bind Port []:

    Accept config from parent node? [y/N]: y
    Accept commands from parent node? [y/N]: y

    Reconfiguring Icinga...

    Local zone name [tb-wsldd-16]:
    Parent zone name [master]:

    Default global zones: global-templates director-global
    Do you want to specify additional global zones? [y/N]:

    Do you want to disable the inclusion of the conf.d directory [Y/n]:
    Disabling the inclusion of the conf.d directory...

    Done.

    Now restart your Icinga 2 daemon to finish the installation!
    buildkite-agent@tb-wsldd-16:~$ sudo systemctl restart icinga2
    ```

4. Restart `sudo systemctl restart icinga2`
5. On `monitor.ddev.com` edit `/usr/local/bin/check_buildkite_agents.sh` to include the hostname of the new instance.

## Icinga2 Monitoring for macOS and Windows Runners

Icinga publishes no macOS agent, so macOS and native Windows runners push their
own results. Every 5 minutes, a launchd agent on macOS runs
`.buildkite/icinga/testbot_icinga_push.sh` from this repository, and a
Scheduled Task on Windows runs `.buildkite/icinga/testbot_icinga_push.ps1`.
Each posts its results to the Icinga API on `monitor.ddev.com` as passive
check results. Each check is also active, running the `dummy` command every
10 minutes; a pushed result postpones it, so the check only fires, and alerts,
when a runner stops pushing.

The scripts report:

| Service | Problem state |
| --- | --- |
| Host check | DOWN after 10 minutes without a result |
| `disk` | `/System/Volumes/Data` on macOS or `C:` on Windows 90% (WARNING) or 95% (CRITICAL) used |
| `load-average` | macOS only: 15-minute load average 7 (WARNING) or 10 (CRITICAL) |
| `buildkite-agent` | Not running (CRITICAL), or a job running 4 hours (WARNING) or 8 hours (CRITICAL) |
| `docker-providers` | A Docker context whose daemon doesn't answer within 20 seconds (CRITICAL); a stopped provider is normal |
| `macos-privacy` | macOS only: a privacy prompt from the last 15 minutes still waiting for a click (CRITICAL), or a program that lost its privacy grants in an upgrade (WARNING); see [macOS Privacy Prompts](#macos-privacy-prompts) |

On macOS, `ICINGA_CHECKS` in `~/.config/ddev-icinga/env` limits the checks, as
on Windows. The Claude Code runner, which has no Buildkite agent, uses
`ICINGA_CHECKS=host,disk,load-average,docker-providers,macos-privacy`.

### Icinga Configuration on `monitor.ddev.com`

Each runner needs a host in Icinga Director and an Icinga API user that can
submit results only for that host. Pull request code runs on the runner and can
read the password, so the user can't touch any other host. The host imports
`ddev-macos-runner` or `ddev-windows-runner`, and is named with the runner's
Tailscale short name. The Windows side of a WSL2 testbot imports
`ddev-windows-host` and is named `<runner>-windows`. Maintainers create the
hosts and users; the steps are in the private `ddev/maintainer-info`
repository, under "Pushed Checks for macOS and Windows Runners" in
`topics/monitoring.md`.

### Runner Setup

1. Create `~/.config/ddev-icinga/env`, readable only by the `testbot` user.
   On Windows, `~` is `%USERPROFILE%`.

    ```bash
    ICINGA_URL=https://monitor.ddev.com:5665
    ICINGA_HOST=tb-macos-arm64-7
    ICINGA_API_USER=push-tb-macos-arm64-7
    ICINGA_API_PASSWORD=<the API user's password>
    ```

    On the Windows side of a WSL2 testbot, whose Buildkite agent runs inside
    WSL, add `ICINGA_CHECKS=host,disk` so only the host and `C:` are checked.

2. Copy the Icinga CA certificate, `/var/lib/icinga2/certs/ca.crt` on
   `monitor.ddev.com`, to `~/.config/ddev-icinga/ca.crt`.
3. From a checkout of this repository, see the results without sending them,
   then install:
    * macOS: `.buildkite/icinga/testbot_icinga_push.sh --dry-run`, then
      `.buildkite/icinga/install_icinga_push.sh`.
    * Windows, in an elevated PowerShell:
      `powershell -ExecutionPolicy Bypass -File .buildkite\icinga\testbot_icinga_push.ps1 -DryRun`,
      then the same with `install_icinga_push.ps1`. The Scheduled Task runs
      as `testbot` without a window, whether or not `testbot` is logged in.

    After that, `testbot_maintenance.sh` reinstalls the script on every build
    of `main`, so runners pick up changes once they are merged. Builds of
    other branches and pull requests don't install; try changes there with the
    dry run.
4. Push failures go to `~/.config/ddev-icinga/push.log`.

## macOS Docker Desktop Test Agent Setup (Apple Silicon)

1. Create the user “testbot” on the machine. Use the password for `ddevtestbot@gmail.com`, available in 1Password.
2. Change the name of the machine to something in keeping with current style, perhaps `testbot-macos-arm64-8`. This is done in **Settings** → **General** → **About** → **Name** and in **Sharing** → **Computer Name** and in **Sharing** → **Local Hostname**.
3. Set up [remote access with Tailscale](#remote-access-with-tailscale), including [Screen Sharing](#macos-runners). When this is done, most other tasks can be done remotely. As a fallback, install Chrome and log the browser into the account used for test runners, which picks up the Chrome Remote Desktop setup, and configure Chrome Remote Desktop to serve.
4. The machine should be on the correct network and have a static IP handed out by DHCP. IP addresses are listed in /etc/hosts on `pi.ddev.site`, so this one should be added.
5. Power should be set up as in ![macos power settings](../images/macos_power_settings.png). On a MacBook those settings don't stop it sleeping when the lid closes; `sudo pmset -a disablesleep 1` does, takes effect without a reboot, and persists. `pmset -g | grep SleepDisabled` should show `1`. Use it only on a machine that stays on AC power, since a closed MacBook that never sleeps gets hot.
6. Auto login should be set up as in ![macos users and groups](../images/macos_users_and_groups.png), see [automatically log in on boot](https://support.apple.com/en-us/HT201476).
7. Remote login should be enabled as in ![macos remote login](../images/macos_remote_login.png).
8. Automatic updates should be set to mostly security only as in ![macos automatic_updatees](../images/macos_automatic_updates.png).
9. Set the time zone to US MT (nearest city: Denver, Colorado).
10. `sudo mkdir -p /usr/local/bin && sudo chown -R testbot /usr/local/bin`
11. Install [Homebrew](https://brew.sh/) `/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"`
12. After installing Homebrew follow the instructions it gives you at the end to add brew to your PATH.
13. Install everything you’ll need with `brew install buildkite/buildkite/buildkite-agent@4 bats-core composer docker docker-buildx docker-compose docker-credential-helper git golang jq mysql-client@8.0 mkcert netcat p7zip && brew install --cask docker-desktop iterm2 ngrok && brew link --force mysql-client`. Colima, Lima, and Podman need the Homebrew `docker` CLI even where Docker Desktop isn't installed. The `docker-desktop` cask needs `sudo`, so run it in a terminal on the machine rather than over a non-interactive SSH command.
14. Run `ngrok authtoken <token>` with token for free account from 1Password.
15. Run `mkcert -install`.
16. If Docker Desktop will be deployed, run Docker manually and go through its configuration routine.
17. If OrbStack will be deployed, install it from [orbstack.dev](https://orbstack.dev).
    * Install with Docker only.
    * Click "Sign in" in the lower left to sign in with OrbStack credentials (normal test runner gmail address; it will receive an email with a login code).
    * Configure it to automatically start and download updates, see ![OrbStack configuration](../images/orbstack_configuration.png).
18. If Rancher Desktop will be deployed, install it.
    * Turn off kubernetes.
    * Set virtualization to VZ
    * Set mount type to VirtioFS
19. Run iTerm. You may need to allow full disk access permissions.
20. Run `mkdir ~/workspace && cd ~/workspace && git clone https://github.com/ddev/ddev`.
21. `git config --global --add safe.directory '*'`.
22. Edit `/usr/local/etc/buildkite-agent/buildkite-agent.cfg` or `/opt/homebrew/etc/buildkite-agent/buildkite-agent.cfg` to add
    * the agent `token` (from [agents tab](https://buildkite.com/organizations/ddev/agents), "Reveal Agent Token").
    * the agent `name` (the name of the machine).
    * `tags`, like `"os=macos,architecture=arm64,osvariant=sonoma,dockertype=dockerformac,rancher-desktop=true,orbstack=true,docker-desktop=true"`
    * `build-path="~/tmp/buildkite-agent/builds"`
    * `git-mirrors-path="~/tmp/buildkite-agent/git-mirrors"` (see [Git Mirrors](#git-mirrors-all-platforms))
23. Start the agent from the [Bash wrapper](#start-buildkite-agent-from-bash), not with `brew services`.
24. Run `bash ~/workspace/ddev/.buildkite/testbot_maintenance.sh`.
25. Run `bash ~/workspace/ddev/.buildkite/sanetestbot.sh` to check your work.
26. The `testbot` user's SSH account is used for monitoring, so `ssh-keygen` and then add the public key `id_testbot` from 1Password to `~/.ssh/authorized_keys` and `chmod 600 ~/.ssh/authorized_keys`.
27. Add the new machine to Icinga by copying an existing Icinga service to the new one. This is done in **Icinga Director** → **Services** → **Single Services** → **Select a Service** → **Clone** → **Deploy**. The new service has to have `by-ssh-address` set to the name of the test runner, and that address needs to be added to `pi.ddev.site`'s `/etc/hosts` file.
28. If `zsh` is the shell configured, add `/etc/zshenv` so that `/usr/local/bin/docker` will be picked up:

    ```bash
    PATH=$PATH:/usr/local/bin:/opt/homebrew/bin
    ```

29. In **System Settings** → **Privacy & Security** → **Full Disk Access**, add `/bin/bash` (see [Start `buildkite-agent` from Bash](#start-buildkite-agent-from-bash)), `iTerm`, and the Docker provider apps, such as OrbStack. This prevents startup dialogs that would stop `buildkite-agent` or `docker` from continuing.
30. Set up the [weekly reboot](#macos).

## Turn Off Spotlight (all macOS runners)

Every macOS runner, whatever Docker provider it uses, should have Spotlight indexing turned off:

```bash
sudo mdutil -a -i off
mdutil -as   # each volume should show "Indexing disabled."
```

Otherwise Spotlight indexes the files every test run creates. Together with `fseventsd`, it can take several CPU cores and gigabytes of memory, which slows the tests. If `fseventsd` stays high afterward, `sudo killall fseventsd` restarts it.

## macOS Privacy Prompts

macOS asks before an app can use some resources: files in protected places,
files on a network volume, the local network, and opening a newly downloaded
app (Gatekeeper). On a testbot nobody sees the dialog, so whatever asked waits
until a test times out, often an hour later. `testbot_maintenance.sh` upgrades
Homebrew packages on every job on purpose, so that a new release of a
dependency breaks the build when it breaks DDEV. But each upgrade can also
bring a new dialog. The scripts find these quickly:

* `macos_brew_upgrade.sh`, run by `testbot_maintenance.sh`, lists what each
  upgrade changed in the log, and as a Buildkite annotation. It removes the
  quarantine from every cask app, so Gatekeeper doesn't ask again. It also
  compares each cask app, each cask binary, and each Homebrew program a
  LaunchAgent starts with what it saw last time. When one changed in a way that
  drops its privacy grants, it says so in the job and in
  `~/.local/state/ddev-testbot/identity-changes.log`.
* `sanetestbot.sh` runs `macos-privacy-check.sh` after it has started the
  provider and published a port. The step fails, and names the app and the
  permission, while a prompt from the last 30 minutes is still waiting.
* The `macos-privacy` [Icinga check](#icinga2-monitoring-for-macos-and-windows-runners)
  reports both, every 5 minutes.

macOS ties a grant to the identity of the program that is "responsible" for
the request: for an app, its bundle ID and signing team; for anything else,
also its path; for an ad-hoc signed program, which most Homebrew formulae are,
its hash. Homebrew puts each version in its own directory, so every upgrade of
a program outside an app bundle loses its grants. Full Disk Access never
prompts: without it, access fails with "Operation not permitted".

To deal with a report:

1. Connect with [Screen Sharing](#macos-runners) and click **Allow** on a
   waiting dialog. If it was dismissed, grant the permission in
   **System Settings** → **Privacy & Security**, in **Full Disk Access**,
   **Files & Folders**, or **Local Network**.
2. For a program listed in `identity-changes.log`, remove its old entries
   from those lists and add it again.
3. Delete `~/.local/state/ddev-testbot/identity-changes.log`, which clears
   the Icinga warning.

### Start `buildkite-agent` from Bash

The Buildkite agent is the responsible program for everything a job starts,
except apps like OrbStack or Kiri, which are responsible for themselves. So
its grants are the ones that count, and as a Homebrew formula, it loses them
on every upgrade. To avoid that, a LaunchAgent starts `/bin/bash`, which runs
the agent as a child process. macOS then charges every request to
`/bin/bash`, which is signed by Apple and doesn't change with Homebrew
upgrades, so it needs Full Disk Access only once. Requests from any program
whose responsible process is a Bash that launchd started, such as the Icinga
push, also get the grant. That's fine on a test runner. A shell in iTerm or
over SSH is charged to iTerm or `sshd`, not to `/bin/bash`.

1. Stop the Homebrew service while the agent has no job:
   `brew services stop buildkite-agent@4`.
2. Create `/usr/local/bin/bk-start.sh`, and make it executable with
   `chmod +x`:

    ```bash
    #!/bin/bash
    # Start buildkite-agent as a child, not with exec, so that /bin/bash stays
    # the process macOS charges privacy requests to. See "macOS Privacy Prompts"
    # in docs/content/developers/buildkite-testmachine-setup.md.
    /opt/homebrew/bin/buildkite-agent start --config /opt/homebrew/etc/buildkite-agent/buildkite-agent.cfg &
    child=$!
    # launchd stops the agent with SIGTERM, which finishes the current job.
    trap 'kill -TERM "${child}" 2>/dev/null' TERM INT
    wait "${child}"
    rc=$?
    # A trapped signal ends wait early; wait for the agent's own exit status,
    # which KeepAlive and the weekly reboot depend on.
    while kill -0 "${child}" 2>/dev/null; do
      wait "${child}"
      rc=$?
    done
    exit "${rc}"
    ```

3. Create `~/Library/LaunchAgents/com.ddev.buildkite-agent.plist`. It keeps
   the Homebrew service's settings: launchd restarts the agent only after a
   failure, so the [weekly reboot](#weekly-reboot-all-platforms) still works.

    ```xml
    <?xml version="1.0" encoding="UTF-8"?>
    <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
    <plist version="1.0">
    <dict>
      <key>Label</key>
      <string>com.ddev.buildkite-agent</string>
      <key>ProgramArguments</key>
      <array>
        <string>/bin/bash</string>
        <string>/usr/local/bin/bk-start.sh</string>
      </array>
      <key>EnvironmentVariables</key>
      <dict>
        <key>PATH</key>
        <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
      </dict>
      <key>RunAtLoad</key>
      <true/>
      <key>KeepAlive</key>
      <dict>
        <key>SuccessfulExit</key>
        <false/>
      </dict>
      <key>ProcessType</key>
      <string>Interactive</string>
      <key>StandardOutPath</key>
      <string>/opt/homebrew/var/log/buildkite-agent.log</string>
      <key>StandardErrorPath</key>
      <string>/opt/homebrew/var/log/buildkite-agent.log</string>
    </dict>
    </plist>
    ```

4. Start it with
   `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.ddev.buildkite-agent.plist`.
   Restart it later with `launchctl kickstart -k gui/$(id -u)/com.ddev.buildkite-agent`.
   Don't run `brew services start buildkite-agent@4` again, which would start
   a second agent.
5. In **System Settings** → **Privacy & Security** → **Full Disk Access**,
   click **+**, press ++cmd+shift+g++, enter `/bin/bash`, and turn it on.
   Remove the old `buildkite-agent` entries.
6. Check that macOS charges requests to Bash. Start a build on the runner,
   then run this in iTerm on it; the output should show `responsible_path=/bin/bash`:

    ```bash
    log show --last 10m --style compact --predicate 'subsystem == "com.apple.TCC" AND eventMessage CONTAINS "AUTHREQ_ATTRIBUTION"' | grep -o 'responsible_path=[^,]*' | sort | uniq -c
    ```

`testbot_maintenance.sh` still pins `buildkite-agent@4`, until every macOS
runner uses the wrapper.

## Additional Colima macOS setup

1. `brew install colima`
2. `colima start vz --cpu 4 --memory 6 --disk 60 --vm-type=vz --mount-type=virtiofs --dns=1.1.1.1`
3. `colima stop vz`

Then the Buildkite agent must be configured with tags `colima_vz=true`.

## Additional Lima macOS setup

1. `limactl create --name=lima-vz --vm-type=vz --mount-type=virtiofs --mount-writable --mount="~/:w" --memory=6 --cpus=4 --disk=60 template:docker`
2. `limactl start lima-vz`
3. `limactl start` prints the context command but doesn't run it, so create the context: `docker context create lima-lima-vz --docker "host=unix://$(limactl list lima-vz --format '{{.Dir}}')/sock/docker.sock"`
4. `docker --context lima-lima-vz run --rm alpine echo ok`, then `limactl stop lima-vz`

Then the Buildkite agent must be configured with tags `lima=true`.

## Additional Podman Rootless macOS Setup

Podman rootless on macOS runs containers in a lightweight VM managed by `podman machine`.

1. Follow the instructions for [Podman on macOS](../users/install/docker-installation.md#macos-podman-rootless) to install Podman and set up a rootless Podman machine with 6GB of memory. On a testbot whose machine was created with the 2GB default, resize it with `podman machine stop && podman machine set --memory 6144`.
2. Verify connectivity: `docker context use podman-rootless && docker ps` should return an empty container list.
3. Stop the machine when done with initial setup: `podman machine stop`

!!!note
    Rootless containers cannot bind to ports below 1024. `test.sh` handles this automatically by setting `DDEV_XDG_CONFIG_HOME` to an isolated config directory and configuring `router-http-port=8080` and `router-https-port=8443` via `ddev config global`.

Then configure the Buildkite agent with tag `podman-rootless=true` in addition to the standard macOS tags:

```
tags="os=macos,architecture=arm64,osvariant=sonoma,...,podman-rootless=true"
```

The `test.sh` script uses `podman machine start` and `docker context use podman-rootless` to activate the provider, then stops the machine in the cleanup trap on exit.

## Additional Apple Container (socktainer) macOS Setup

[socktainer](https://github.com/socktainer/socktainer) serves the Docker API on top of Apple's [`container`](https://github.com/apple/container), which runs each container in its own lightweight VM. It needs macOS 26 or later on Apple Silicon.

1. `brew install container socktainer`
2. `container system start --enable-kernel-install` to install the recommended kernel once, then `container system stop`.
3. Don't run either as a `brew services` service; test jobs start and stop them like the other providers.
4. Verify:

    ```bash
    container system start
    socktainer &
    docker --context socktainer run --rm alpine echo ok
    kill %1 && container system stop
    ```

    socktainer creates the `socktainer` Docker context the first time it runs.

5. Over Screen Sharing, publish a port and request it, so macOS asks whether `container-runtime-linux` may access the local network, and click Allow:

    ```bash
    container system start
    container run -d --name ptest -p 18089:80 nginx:alpine
    curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18089
    container rm -f ptest && container system stop
    ```

    `curl` must print `200`. Until someone clicks Allow, every published port resets ("Connection reset by peer") and containers can't reach the host, so nearly every networking test fails. On a testbot nobody sees the prompt: a test job raises it and leaves it waiting on the screen. If it was dismissed, turn `container-runtime-linux` on in System Settings → Privacy & Security → Local Network.

    The prompt comes back after every upgrade of `container`, because macOS treats each new build as a new program. There is no command-line or MDM way to pre-approve it. Run `brew pin container` so `testbot_maintenance.sh`'s `brew upgrade` skips it, and upgrade on purpose while someone is on Screen Sharing: `brew unpin container && brew upgrade container && brew pin container`, then repeat this step.

    Don't do this step, or start Apple Container at all, over SSH. An SSH session can't show the prompt, and `container system start` run from one registers the service in the `user/<uid>` launchd domain, where a later test job reuses it instead of starting its own.

    To tell from the command line whether a prompt is waiting, look for Local Network checks of the forwarder in the system log. Each blocked connection to a container logs one:

    ```bash
    log show --last 10m --style compact --predicate 'process != "log" AND eventMessage CONTAINS "LocalNetwork: found bundle id com.apple.container.container-runtime-linux"'
    ```

    Any output means a test job's published ports are being blocked: allow `container-runtime-linux` over Screen Sharing. The same failures appear in the Apple Container log as `backend - connect failed: ... No route to host (errno: 65)`.

Then the Buildkite agent must be configured with tag `socktainer=true`.

### Troubleshooting socktainer Testbots

Start from what the build shows. Most socktainer failures on a testbot come from the machine's state, not from the code under test.

**Dozens of tests fail with `connection reset by peer` or `EOF` on host ports**, often with "ddev-router is running, but nothing answers on host port(s)" from the first project start, while containers answer requests from inside. A Local Network prompt for `container-runtime-linux` is waiting on that testbot's desktop.

1. Over SSH, run the `log show` command from step 5 above. Any output confirms it.
2. Over Screen Sharing, click Allow on the prompt, or turn `container-runtime-linux` on in System Settings → Privacy & Security → Local Network. Several `container-runtime-linux` entries are normal: each build of `container` gets its own.
3. Rerun the published-port check from step 5 over Screen Sharing, or rebuild the failed build from the Buildkite UI. Nothing else needs restarting.

This usually follows an upgrade of `container`, and it hits every socktainer testbot at once unless someone answered the prompt on some of them. One testbot passing while the others fail with the same versions points here too: the Local Network setting is stored separately on each machine.

**Apple Container started by hand is gone by the time a job runs.** Expected: a test job for any other provider stops Apple Container and socktainer before it starts its own provider, and a socktainer job starts them again. Don't rely on leaving them running between jobs.

**`launchctl print user/$(id -u)` lists `com.apple.container.apiserver`.** Someone ran `container system start` over SSH, and the next socktainer job reuses that service instead of starting its own. When no job is running on the testbot, stop it with `container system stop`. The next socktainer job starts it in the desktop session's `gui/<uid>` domain.

**Rerunning only socktainer.** Rebuild the failed build from the Buildkite UI. Any push to a pull request starts new builds that cancel the ones still running for it, even a push with `[skip ci]`. Wait for a build you need to finish before pushing to its branch.

## Additional Kiri macOS Setup (Experimental)

[Kiri](https://github.com/libracoder/kiri) serves the Docker Engine API from one small Linux VM. DDEV needs Kiri 0.3.0 or later. The `macos-kiri` pipeline (`.buildkite/macos-kiri.yml`) runs the test suite on it, and the `perf: kiri` step of `.buildkite/perf-macos-shared-providers.yml` benchmarks it nightly on `tb-macos-arm64-5`.

1. `brew install --cask libracoder/kiri/kiri`
2. Over Screen Sharing, open the app once with `open -a Kiri` and answer its prompts. It asks for an administrator password to link `/var/run/docker.sock`, creates the `kiri` Docker context, and installs the LaunchAgent `dev.kiri.daemon`. Don't do this over SSH, where the prompts can't be answered.
3. Verify:

    ```bash
    kiri --version
    kiri doctor
    docker --context kiri run --rm alpine echo ok
    ```

4. Move Kiri's local-domain routers off ports 80/443, which the DDEV router of every provider's jobs needs. The setting persists, and Kiri jobs set it again:

    ```bash
    kiri domains set --http 38080 --https 38443
    ```

5. Kiri puts its `kiri` and `docker` commands in `~/.kiri/bin` and adds that directory to `PATH` only in shell startup files, which the Buildkite agent doesn't read. `lib-provider.sh` appends it to `PATH` for every job.
6. Kiri links `/var/run/docker.sock` to its own socket, so a tool that uses that path instead of a Docker context now talks to Kiri. The test jobs select their provider with `DOCKER_CONTEXT`, so they aren't affected.

Then the Buildkite agent must be configured with tag `kiri=true`.

A Kiri job starts Kiri with `kiri start`, or `open -a Kiri` if that doesn't bring it up, and sets the domain ports from step 4 again. `lib-provider.sh` counts 38080/38443 as idle provider ports; if you change them, change `KIRI_DOMAIN_PORTS` there too. Jobs for other providers stop Kiri, by unloading the LaunchAgent (`launchctl bootout gui/<uid>/dev.kiri.daemon`), only when it holds a port they need; perf jobs and `testbot_disk_cleanup.sh` stop it along with every other provider. The VM sleeps after a minute idle, so leaving Kiri running between jobs costs little.

Kiri updates itself, and Homebrew may upgrade it too, so the Kiri version can change between builds. Each job prints `kiri version=` near the top of its log; compare it when a build starts failing. `test.sh` uploads `~/.kiri/logs/` as build artifacts, and a job that fails to reach Docker runs `kiri doctor`.

Run the `macos-kiri` pipeline only on pushes to `main`. In its Buildkite pipeline settings, turn off "Build pull requests" and set the branch filter to `main`. To test a pull request that changes Kiri support, start a build for its branch from the Buildkite UI.

## Claude Code Self-Hosted Runner (macOS)

One macOS runner also runs a Claude Code self-hosted runner, so maintainers can start claude.ai sessions on it. It runs as `testbot`, from the LaunchAgent `~/Library/LaunchAgents/com.anthropic.claude-self-hosted-runner.plist` with `RunAtLoad` and `KeepAlive`. Its `ProgramArguments` are:

```bash
/opt/homebrew/bin/claude self-hosted-runner \
  --environment-secret-file /Users/testbot/.config/claude-runner/environment-secret \
  --base-dir /Users/testbot/claude-runner --client-label macos-claude \
  --use-anthropic-git-proxy --configure-git --remove-session-state \
  --release-idle-session-min 30 --push-outcome-on-release --health-port 0 \
  --log-file /Users/testbot/Library/Logs/claude-self-hosted-runner.log \
  --hooks-dir /Users/testbot/.config/claude-runner/hooks
```

launchd doesn't expand `~`, so the plist uses absolute paths. After changing it, reload the agent while no session is running, because reloading ends the running session:

```bash
launchctl bootout gui/$(id -u) ~/Library/LaunchAgents/com.anthropic.claude-self-hosted-runner.plist
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.anthropic.claude-self-hosted-runner.plist
```

Every session runs as `testbot`, whoever started it, and gets anything `testbot` has. So keep `testbot` free of personal identity and setup:

* No SSH key that GitHub accepts, in `~/.ssh`, in the keychain, or behind an agent such as 1Password's. Never connect to the runner with `ssh -A`, because sessions could then sign with your keys. Keep `~/.ssh/config` neutral, so `ssh` ignores any agent:

    ```text
    Include /Users/testbot/.colima/ssh_config

    Host *
      IdentityAgent none
    ```

* No personal dotfiles, commit signing setup such as `~/.ssh/allowed_signers`, or password manager signed in.
* No `gh auth login`, and no `GH_TOKEN` or `GITHUB_TOKEN` that can write or that belongs to a person.
* Only generic instructions and skills in `~/.claude`. Every session loads `~/.claude/CLAUDE.md` and `~/.claude/skills`, so personal ones apply to everyone. Instructions to use `gh` fail there, as described below.

Sessions reach GitHub as the person who started them: HTTPS Git through Anthropic's proxy, and the GitHub MCP tools. Each maintainer connects GitHub on claude.ai under **Settings** → **Connectors** → **GitHub**, and picks a repository when starting a session. A session started without a repository gets no clone and no GitHub tools. To push to a fork, the session attaches the fork with push access instead of using SSH.

`gh` in a session is `/opt/homebrew/bin/gh`, which isn't logged in, so it doesn't work. Sessions have no GitHub search either, which Claude Code offers only through `gh api`. On self-hosted runners, Claude Code routes only Git through the session's proxy, and `gh` is the machine's own CLI, although the runner log reports `gh_path_shim=true`. To give sessions `gh` for reading and searching, set `GH_TOKEN` for `testbot` to a fine-grained token of a GitHub machine user, with read-only access to public repositories. Writes still go only through the session's own account.

The runner clones each repository to `~/claude-runner/<owner>/<repo>` and reuses that checkout for the next session, whoever starts it. A post-session hook cleans it with [`claude-runner-sweep`](https://github.com/ddev/coder-ddev/blob/main/modules/claude-self-hosted-runner/files/claude-runner-sweep) from the Coder runner template. The sweep stashes uncommitted changes in the runner's clones, removes worktrees, deletes extra clones that hold nothing unpushed, and moves the others to `~/.local/state/claude-runner-rescue/`. The runner clears the stash list between sessions, so the sweep keeps each stash under a ref. Install it with the hook:

```bash
mkdir -p ~/.local/bin ~/.config/claude-runner/hooks
curl -fsSL https://raw.githubusercontent.com/ddev/coder-ddev/main/modules/claude-self-hosted-runner/files/claude-runner-sweep -o ~/.local/bin/claude-runner-sweep
chmod +x ~/.local/bin/claude-runner-sweep
printf '#!/bin/bash\nexec "$HOME/.local/bin/claude-runner-sweep" "$HOME/claude-runner"\n' > ~/.config/claude-runner/hooks/post-session
chmod +x ~/.config/claude-runner/hooks/post-session
```

To add `--hooks-dir` to the LaunchAgent, append to its arguments, then reload it as above:

```bash
/usr/libexec/PlistBuddy -c "Add :ProgramArguments: string --hooks-dir" -c "Add :ProgramArguments: string /Users/testbot/.config/claude-runner/hooks" ~/Library/LaunchAgents/com.anthropic.claude-self-hosted-runner.plist
```

To find work a session left uncommitted, run `git for-each-ref refs/runner-rescue` in the checkout, and `git stash apply <ref>` to restore one. `~/.local/state/claude-runner-rescue/log` lists everything the sweep did. Rescues are kept for 30 days. Every later session can read them, whoever started it, which is fine for maintainers' open-source work. They are local refs, so a plain `git push` doesn't send them.

Check `testbot` over SSH:

```bash
ssh-keygen -F github.com >/dev/null || curl -fsSL https://api.github.com/meta | jq -r '.ssh_keys[] | "github.com " + .' >> ~/.ssh/known_hosts
ssh -T git@github.com
# Expect "Permission denied (publickey)"
ssh -G github.com | grep -i identityagent
# Expect "identityagent none"
gh auth status
# Expect "You are not logged into any GitHub hosts", unless you set a read-only GH_TOKEN
```

Then start a session with a repository selected, and ask Claude to run `whoami`, `ssh -T git@github.com`, `git ls-remote origin HEAD` and `git status`, and to call the GitHub MCP tool `get_me`. Expect `testbot`, the same SSH refusal, a commit hash, a clean checkout, and the GitHub login of the person who started the session.

### Maintaining the Claude Code Runner Like a Testbot

Sessions on this runner start Docker providers, run DDEV, and run its tests,
so they meet the same [macOS privacy prompts](#macos-privacy-prompts) as
Buildkite jobs. No Buildkite job runs `testbot_maintenance.sh` there, so set
up the same upgrade, checks, and monitoring by hand. Sessions follow the
testbots' rules from `~/.claude/CLAUDE.md`: they never power off, reset, or
prune the shared Docker providers.

1. Start the runner from Bash, for the same reason as
   [`buildkite-agent`](#start-buildkite-agent-from-bash). The runner is the
   responsible process for every session, and macOS identifies it by its
   versioned path, such as
   `/opt/homebrew/Caskroom/claude-code@latest/2.1.337/claude`, so each
   `claude-code` upgrade drops its grants. Create
   `~/.config/claude-runner/start.sh`, and make it executable:

    ```bash
    #!/bin/bash
    # Start the runner as a child, not with exec, so that /bin/bash stays the
    # process macOS charges privacy requests to.
    /opt/homebrew/bin/claude "$@" &
    child=$!
    trap 'kill -TERM "${child}" 2>/dev/null' TERM INT
    wait "${child}"
    rc=$?
    while kill -0 "${child}" 2>/dev/null; do
      wait "${child}"
      rc=$?
    done
    exit "${rc}"
    ```

    Then make the LaunchAgent run it, and reload the LaunchAgent as above, while no session is running:

    ```bash
    /usr/libexec/PlistBuddy -c "Set :ProgramArguments:0 /bin/bash" -c "Add :ProgramArguments:1 string /Users/testbot/.config/claude-runner/start.sh" ~/Library/LaunchAgents/com.anthropic.claude-self-hosted-runner.plist
    ```

    The arguments now start with `/bin/bash /Users/testbot/.config/claude-runner/start.sh self-hosted-runner`.
    Give `/bin/bash` Full Disk Access as in step 5 there. Every session then
    has it too; `testbot` holds no personal data, as described above.

2. Upgrade Homebrew every night with `macos_brew_upgrade.sh` from `main`.
   The runner starts each session from its own versioned path, which a
   `claude-code` upgrade removes, so the script upgrades `claude-code` only
   while no session runs, and then restarts the runner. Create
   `~/.config/claude-runner/maintenance.sh`, and make it executable:

    ```bash
    #!/bin/bash
    # Nightly upgrade of the Claude Code runner, like testbot_maintenance.sh on
    # the testbots. See "Maintaining the Claude Code Runner Like a Testbot" in
    # docs/content/developers/buildkite-testmachine-setup.md.
    set -u
    export PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin
    repo=${HOME}/.local/share/ddev-main
    runner=gui/$(id -u)/com.anthropic.claude-self-hosted-runner
    echo "--- $(date)"
    if [ -d "${repo}/.git" ]; then
      git -C "${repo}" pull -q --ff-only
    else
      git clone -q --depth 1 https://github.com/ddev/ddev "${repo}"
    fi
    if pgrep -f 'claude-code@latest/.*/claude --print' >/dev/null; then
      echo "A session is running; not upgrading claude-code tonight"
      BREW_UPGRADE_SKIP_CASKS=claude-code@latest bash "${repo}/.buildkite/macos_brew_upgrade.sh"
    else
      before=$(realpath /opt/homebrew/bin/claude)
      bash "${repo}/.buildkite/macos_brew_upgrade.sh"
      if [ "$(realpath /opt/homebrew/bin/claude)" != "${before}" ]; then
        launchctl kickstart -k "${runner}"
      fi
    fi
    if [ -f "${HOME}/.config/ddev-icinga/env" ]; then
      bash "${repo}/.buildkite/icinga/install_icinga_push.sh"
    fi
    ```

    Run it at 03:17 every night from
    `~/Library/LaunchAgents/com.ddev.claude-runner-maintenance.plist`, then
    load it with `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.ddev.claude-runner-maintenance.plist`:

    ```xml
    <?xml version="1.0" encoding="UTF-8"?>
    <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
    <plist version="1.0">
    <dict>
      <key>Label</key>
      <string>com.ddev.claude-runner-maintenance</string>
      <key>ProgramArguments</key>
      <array>
        <string>/bin/bash</string>
        <string>/Users/testbot/.config/claude-runner/maintenance.sh</string>
      </array>
      <key>StartCalendarInterval</key>
      <dict>
        <key>Hour</key>
        <integer>3</integer>
        <key>Minute</key>
        <integer>17</integer>
      </dict>
      <key>StandardOutPath</key>
      <string>/Users/testbot/Library/Logs/claude-runner-maintenance.log</string>
      <key>StandardErrorPath</key>
      <string>/Users/testbot/Library/Logs/claude-runner-maintenance.log</string>
    </dict>
    </plist>
    ```

3. Set up the [Icinga push](#runner-setup) with
   `ICINGA_CHECKS=host,disk,load-average,docker-providers,macos-privacy`, since
   the runner has no Buildkite agent. The nightly script reinstalls it from
   `main`. The `macos-privacy` check alerts on a prompt a session left
   waiting, and on grants an upgrade dropped.

## macOS Disk Space Cleanup

Each provider on a shared macOS testbot keeps its own VM disk, which grows to its high-water mark and keeps every image it has pulled. Two things keep this in check:

* `testbot_maintenance.sh`, run around every job, removes dangling images, returns freed blocks to the host with `fstrim`, deletes orphaned Mutagen caches and old `buildx` refs, and prunes all unused images and the Go build and Homebrew caches when the disk is at least `LOW_DISK_PCT` (70) percent used. A job can add about 20 points while it runs, so that threshold sits that far below the Icinga `disk` warning at 90%, computed the same way.
* `testbot_disk_cleanup.sh`, run nightly by the `testbot-disk-cleanup.yml` pipeline, starts each provider in turn, removes everything it holds, and recreates a Podman or Lima VM whose container storage is still more than 70% full. It also prunes Apple Container's own storage with the `container` CLI, returns Kiri's freed space with `kiri storage reclaim`, and empties the Go build cache, the Homebrew download cache and Rancher Desktop's updater cache.

To target one machine, the scheduled pipeline needs a `testbot=<hostname>` tag on each agent, for example `tags="...,testbot=tb-macos-arm64-5"`. The nightly `perf-*.yml` pipelines use the same tag to run each leg on one machine. `wsl2-test-runner-setup.sh` adds it on WSL2 testbots; add it by hand on macOS and Windows. The Buildkite pipeline `testbot-disk-cleanup` runs `.buildkite/testbot-disk-cleanup.yml` every day at 09:00 UTC (02:00 MST), when the testbots are usually idle. It has no push or pull request trigger.

## Windows and WSL2 Disk Space Cleanup

WSL2 distros and Docker Desktop keep their disks in `.vhdx` files on `C:`. A `.vhdx` file grows as data is written and doesn't shrink when data is deleted, so `C:` can fill up while the distros inside have plenty of free space. The Icinga `disk` check of `C:` warns at 90% (see [Icinga2 Monitoring for macOS and Windows Runners](#icinga2-monitoring-for-macos-and-windows-runners)).

To compare each disk file with the space used inside it, in PowerShell:

```powershell
Get-ChildItem HKCU:\Software\Microsoft\Windows\CurrentVersion\Lxss | ForEach-Object { Get-ItemProperty $_.PSPath } |
  Where-Object { $_.PSObject.Properties['BasePath'] } | ForEach-Object {
    $vhdx = Join-Path ($_.BasePath -replace '^\\\\\?\\', '') 'ext4.vhdx'
    if (Test-Path $vhdx) { '{0,7:N1} GB  {1}' -f ((Get-Item $vhdx).Length / 1GB), $_.DistributionName }
  }
'{0,7:N1} GB  Docker Desktop data' -f ((Get-Item "$env:LOCALAPPDATA\Docker\wsl\disk\docker_data.vhdx").Length / 1GB)
wsl -d Ubuntu -e df -h /
```

### Sparse WSL2 Disks

Don't use sparse disk files on the testbots. A sparse file gives space back to Windows soon after Linux deletes data, but Microsoft still calls sparse disks experimental (see [`.wslconfig` experimental settings](https://learn.microsoft.com/en-us/windows/wsl/wsl-config#experimental-settings)). On 2026-12-06, within hours of being converted to sparse, `tb-wsl-12` and `tb-wsl-16` both had files that read back as zeros and directory blocks that failed their checksums. ext4 then remounted their root filesystems read-only. `tb-wsl-12`'s disk had been created that morning. The cause isn't proven, but both runners were [rebuilt](#replacing-a-runners-distro) with normal disks.

Make sure `~/.wslconfig` doesn't set `sparseVhd=true`, which makes every new distro sparse. To check whether a disk is sparse, run `fsutil sparse queryflag <path to ext4.vhdx>`. To make a sparse disk normal again, stop Docker Desktop, run `wsl --shutdown`, and then run `wsl --manage <distro> --set-sparse false`. `diskpart` refuses to compact a sparse file ("must not be sparse"). Microsoft's [WSL disk space guide](https://learn.microsoft.com/en-us/windows/wsl/disk-space) covers checking and resizing disks.

### Reclaiming Disk Space

Wait until the agent has no job running (`ps -eo args | grep 'buildkite-agent bootstrap'` inside the distro shows nothing), or pause it in Buildkite. Then, in an elevated PowerShell (an SSH session is elevated):

1. Delete Docker data. For Docker Desktop, or Docker CE inside a distro:

    ```bash
    docker system prune -af --volumes
    docker builder prune -af
    ```

    Docker CE inside WSL also leaks containerd snapshots that `docker system prune` can't see: `docker system df` shows image data with no images. Remove the leases that hold them, as root in the distro, and containerd deletes the snapshots:

    ```bash
    for n in moby moby_history; do ctr -n "$n" leases ls -q | xargs -r ctr -n "$n" leases rm --sync; done
    ```

    The `-ce` installer-test distros keep `/var/lib/containerd` after the test uninstalls Docker CE. Delete it if `containerd` is no longer installed in that distro.
2. Return freed blocks to the disk files. `fstrim` is in `/usr/sbin`, which isn't on the `PATH` that `wsl -e` uses. Docker Desktop's own disk discards freed blocks as it goes.

    ```powershell
    wsl -d Ubuntu -u root -e /bin/sh -c 'PATH=/usr/sbin:/sbin:$PATH fstrim -av'
    ```

3. Stop Docker Desktop, then shut down WSL with `wsl --shutdown`. `start-docker-desktop.sh` never runs `docker desktop stop`, because it has broken WSL2 integration in the past, so check integration after the restart below.
4. Shrink each large disk file:
    * Compact a distro's `ext4.vhdx`, or Docker Desktop's `docker_data.vhdx`, with `diskpart /s compact.txt`, where `compact.txt` holds the lines below:

        ```text
        select vdisk file="C:\Users\testbot\AppData\Local\Packages\CanonicalGroupLimited.Ubuntu_79rhkp1fndgsc\LocalState\ext4.vhdx"
        attach vdisk readonly
        compact vdisk
        detach vdisk
        ```

    * When a distro's disk file stays much larger than the data in it, [replace the distro](#replacing-a-runners-distro).
5. Reboot. `wsl --shutdown` can leave the WSL VM (`vmwp`, `vmmemWSL`) running, and it keeps an unregistered disk open, so `C:` gets the space back only after a reboot. Auto-logon then starts the distro and the agent again: the `Start WSL2` scheduled task on the mirrored-networking runners, and Docker Desktop's integration on a Docker Desktop runner. To start Docker Desktop from an SSH session without rebooting, use a scheduled task with an interactive logon, such as `DDEVStartDockerDesktopDetached`, since it is a GUI app.
6. Check that the agent reconnected in Buildkite, and that `docker run --rm busybox echo ok` works inside each distro that uses Docker.

On 2026-11-25, compacting freed 81 GB on `tb-wsl-16` and 230 GB on `tb-win11-10`. On 2026-12-06, these steps freed about 448 GB across the five Windows testbots, including 108 and 116 GB on `tb-wsl-12` and `tb-wsl-14` by rebuilding Ubuntu.

## Performance Benchmark Harness Prerequisites

The nightly performance benchmark harness (`perf/`, see `perf/README.md`)
needs Node.js on every testbot, for the Puppeteer-driven Drupal install metric
(`perf/metrics/03-drupal-install/`). On Linux, Puppeteer's downloaded Chrome
build also needs a handful of OS shared libraries a bare testbot image doesn't
ship with.

### WSL2 / Linux testbots (docker-ce or Docker Desktop's WSL2 backend)

On a WSL2 runner, [wsl2-test-runner-setup.sh](scripts/wsl2-test-runner-setup.sh) installs both. Other Linux testbots need these steps.

1. Install Node.js 22, matching the version `perf-linux.yml` uses:

    ```bash
    curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -
    sudo apt-get install -y nodejs
    ```

2. Install Chrome's runtime shared library dependencies. A bare Ubuntu 24.04
   image is missing all of these; without them Puppeteer fails the first time
   it tries to launch Chrome, with an error like `error while loading shared
   libraries: libatk-1.0.so.0` (or any of the others below, one at a time as
   each is fixed):

    ```bash
    sudo apt-get install -y \
      libatk1.0-0t64 libatk-bridge2.0-0t64 libcups2t64 libasound2t64 \
      libxkbcommon0 libgbm1 libx11-6 libxext6 libxcb1 libcairo2 \
      libpango-1.0-0 libxcomposite1 libxdamage1 libxfixes3 libxrandr2 \
      libatspi2.0-0t64
    ```

    The `t64` suffix on some of these is Ubuntu 24.04-specific: it renamed
    several packages during the 64-bit `time_t` ABI transition (`libatk1.0-0`
    → `libatk1.0-0t64`, etc.). Older or non-Ubuntu distros use the
    un-suffixed names. This list was derived by running `ldd` against the
    actual downloaded Chrome binary
    (`~/.cache/puppeteer/chrome/linux-*/chrome-linux64/chrome`); if a future
    Chrome version needs more, `ldd <path-to-chrome> | grep "not found"` shows
    what's still missing.

### macOS testbots

Add `node` to the `brew install` list in step 13 of the macOS setup above.

### Traditional (native) Windows testbots

Install Node.js with `winget install -e OpenJS.NodeJS.LTS` (see step 6 of Windows Test
Agent Setup above). Confirmed working, including headless Chrome launching
from the NSSM-installed `buildkite-agent` service context.

## What Each Pipeline Builds

Each pipeline's Buildkite settings decide which pushes and pull requests start it. Pipelines for less common setups build pull requests only from branches on `ddev/ddev`, not from forks. To test a forked pull request on one of them, start a build by hand, as [Running Targeted Builds on Specific Pipelines](#running-targeted-builds-on-specific-pipelines) describes.

| Builds | Pipelines |
| --- | --- |
| `main`, and every pull request, including forks | `macos-lima`, `macos-colima-vz`, `macos-orbstack`, `ddev-macos-arm64-mutagen` |
| `main`, and pull requests from branches on `ddev/ddev` | `wsl2-docker-desktop`, `wsl2-mirrored`, `ddev-windows-mutagen`, `ddev-windows-installer`, `macos-rancher-desktop` |
| `main` only | `macos-kiri`, `macos-podman-rootless`, `macos-socktainer` |
| Nightly at 03:00 UTC, on `main` | The `ddev-perf-*` pipelines |
| Nightly at 09:00 UTC, on `main` | `testbot-disk-cleanup` |

## Running Targeted Builds on Specific Pipelines

To test a branch against only selected pipelines (e.g. WSL2 only) or to run a subset of tests without waiting for the full matrix:

1. Push your branch to upstream.
2. In the [Buildkite dashboard](https://buildkite.com/ddev), open the pipeline you want (e.g. "wsl2-mirrored").
3. Click **New Build** and set the branch to your branch name.
4. Expand **Environment Variables** and add:

    ```
    TESTARGS=-run TestCheck -failfast
    ```

    Adjust the `-run` pattern to match the tests you want. Use a common prefix where possible. If you need `|` for alternation, wrap the regular expression in single quotes so the shell does not interpret the pipe as a pipeline operator:

    ```
    TESTARGS=-run 'TestCheckLiveConnectivity|TestCheckMkcertInstallation' -failfast
    ```

    `TESTARGS` defaults to `-failfast` when not set, so include `-failfast` explicitly if you want it.

5. Click **Create Build**.

To start the same build from the command line, use a Buildkite token with the `write_builds` scope. For a pull request from a fork, name its branch as `<owner>:<branch>`:

```bash
bk build create --org ddev --pipeline wsl2-mirrored --commit <full commit SHA> --branch <owner>:<branch> --pull-request-id <PR number> --ignore-branch-filters -e "TESTARGS=-run TestCheck -failfast"
```

Use `[skip ci]` in your commit message to prevent all pipelines from triggering automatically when you push, then manually trigger only the pipelines you need. A build started by hand, from the UI or with `bk build create`, runs its tests even when the commit message contains `[skip ci]`. To skip that manual step, put `[only <pipeline> ...]` in the commit subject instead, such as `[only macos-socktainer]`, and only the named pipelines run their tests. See [Running Only Some Buildkite Pipelines](maintainers.md#running-only-some-buildkite-pipelines).
