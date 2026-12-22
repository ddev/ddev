---
hide:
  - toc
search:
  boost: .2
---
# GitHub Self-Hosted Agent Setup

We are using GitHub Self-Hosted Agents for Windows and macOS testing. The build machines and agents must be set up before use.

## Windows Agent Setup

1. Create the user “testbot” on the machine. Use the password for `ddevtestbot@gmail.com`, available in 1Password.
2. In admin PowerShell, `Set-ExecutionPolicy -Scope "CurrentUser" -ExecutionPolicy "RemoteSigned"`.
3. In admin PowerShell, download and run [windows_buildkite_start.ps1](scripts/windows_buildkite_start.ps1) with `curl <url> -O windows_buildkite_start.ps1`.
4. After restart, in administrative Git Bash window, `Rename-Computer <testbot-win10(home|pro)-<description>-1`.
5. Now download and run [windows_github_agent_setup.sh](scripts/windows_github_agent_setup.sh).
6. Launch Docker. It may require you to take further actions.
7. Set up [remote access with Tailscale](buildkite-testmachine-setup.md#remote-access-with-tailscale). As a fallback, log into Chrome with the user `ddevtestbot` and enable Chrome Remote Desktop.
8. Enable `gd`, `fileinfo`, and `curl` extensions in `/c/tools/php*/php.ini`.
9. If a laptop, set the “lid closing” setting in settings to do nothing.
10. Set the “Sleep after time” setting in settings to never.
11. Run [Microsoft Sysinternals Autologon](https://learn.microsoft.com/en-us/sysinternals/downloads/autologon), enter the credentials for the main Windows user, and select **Enable** to log in automatically at startup.
12. Add the path `C:\Program Files\git\bin` to the very front of the *system* environment variables. Otherwise Windows will try to use its own `bash.exe` or PowerShell.
13. Install the GitHub self-hosted runner software using the “Add New” instructions on <https://github.com/organizations/ddev/settings/actions>. When it asks if you want it as a service: yes, you do.
14. Run `.buildkite/sanetestbot.sh` to check your work.
15. Reboot the machine and do a test run. (On Windows, the machine name only takes effect on reboot.)

## macOS Signing Runner Setup

The `sign-macos` job in `main-build.yml` normally runs on a GitHub-hosted `macos-latest` runner. When GitHub has no hosted Mac for it, a release can move the job to a self-hosted runner labeled `macos-signer`, as [Release Management](release-management.md#environment-variables-required) describes.

That runner stays online between releases, and it receives the Developer ID certificate and the push secrets. Anything that other code leaves on it could read those secrets later, so two things protect it:

* **Its runner group accepts only `main-build.yml` from `main` and from release tags.** A workflow changed in a forked pull request runs from the pull request's ref, so it can't use the runner.
* **It runs nothing else.** Use a dedicated Mac, or a macOS virtual machine, for example with `tart`. The VM can run on a testbot, but under its own macOS user. Buildkite runs code from forked pull requests as `testbot`, which could change the VM's disk image.

Create the runner group before you register the runner, at <https://github.com/organizations/ddev/settings/actions/runner-groups>:

1. Click **New runner group** and name it `macos-signer`. Leave the `Default` group as it is.
2. For **Repository access**, choose "Selected repositories", with only `ddev/ddev`. Also check "Allow public repositories", because a runner group serves only private repositories by default.
3. For **Workflow access**, choose "Selected workflows", with `ddev/ddev/.github/workflows/main-build.yml@refs/heads/main`. If you can't restrict the workflows, stop here and don't register the runner.

Then set up the Mac or VM:

1. Create a macOS user for the runner, and turn on automatic login for it. The runner's service starts only when that user logs in.
2. Install the tools by hand, because the job doesn't install anything on a self-hosted runner: `brew install 1password-cli gnu-getopt jq`, and Xcode or its command-line tools, which provide `codesign`, `notarytool`, and `stapler`. Do this before you register the runner, which saves the current `PATH` for its jobs.
3. Download and unpack the GitHub self-hosted runner software, using the “Add New” instructions on <https://github.com/organizations/ddev/settings/actions>.
4. Register it in the group with the token from that page, and install it as a service:

    ```bash
    ./config.sh --url https://github.com/ddev --token <token> --runnergroup macos-signer --labels macos-signer
    ./svc.sh install
    ./svc.sh start
    ```

5. Check that the runner is "Idle" in the `macos-signer` group.
6. Reboot, and check that it comes back online.
7. Test it with `gh workflow run main-build.yml -R ddev/ddev --ref main -f macos_runner=self-hosted`.

Before you sign a release on this runner, add the release's tag to the group's **Workflow access**, such as `ddev/ddev/.github/workflows/main-build.yml@refs/tags/v1.25.0`. Without that entry, the job waits in the queue. Remove the entry after the release. GitHub's documentation says to pin a workflow like this one to a branch, so check that a tag build reaches the runner before you rely on it.
