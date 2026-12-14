# DDEV Installation

Once you’ve [installed a Docker provider](docker-installation.md), you’re ready to install DDEV!

=== "macOS"

    ## macOS

    ### Homebrew

    [Homebrew](https://brew.sh/) is the easiest and most reliable way to install and [upgrade](./ddev-upgrade.md) DDEV:

    ```bash
    # Install DDEV
    brew install ddev/ddev/ddev

    # One-time initialization of mkcert
    mkcert -install
    ```

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ### Install Script

    The [install script](https://github.com/ddev/ddev/blob/main/scripts/install_ddev.sh) is another option. It downloads, verifies, and sets up the `ddev` executable:

    ```bash
    # Download and run the install script
    curl -fsSL https://ddev.com/install.sh | bash
    ```

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ??? "Do you still have an old version after installing or upgrading?"
        If `ddev --version` still shows an older version than you installed or upgraded to, use `which -a ddev` to find out where another version of the `ddev` executable must be installed. See the ["Why Do I Have An Old DDEV" FAQ](../usage/faq.md#why-do-i-have-an-old-ddev).
    ??? "Need a specific version?"
        Use the `-s` argument to specify a specific stable or prerelease version:

        ```bash
        # Download and run the script to install DDEV v1.24.10
        curl -fsSL https://ddev.com/install.sh | bash -s v1.24.10
        ```

=== "Linux"

    ## Linux

    ### Debian/Ubuntu

    DDEV’s Debian and RPM packages work with `apt` and `yum` repositories and most variants that use them, including Windows WSL2:

    ```bash
    # Ensure sudo credentials are cached for copy/paste of this block
    sudo true

    # Add DDEV’s GPG key to your keyring
    sudo apt-get update && sudo apt-get install -y curl
    sudo install -m 0755 -d /etc/apt/keyrings
    curl -fsSL https://packages.ddev.com/public/gpg.key | sudo tee /etc/apt/keyrings/ddev.asc > /dev/null
    sudo chmod a+r /etc/apt/keyrings/ddev.asc

    # Remove old repository files if present
    sudo rm -f /etc/apt/keyrings/ddev.gpg /etc/apt/sources.list.d/ddev.list

    # Add DDEV releases to your package repository
    printf "Types: deb\nURIs: https://packages.ddev.com/public/deb/ubuntu\nSuites: stable\nComponents: main\nSigned-By: /etc/apt/keyrings/ddev.asc\n" | sudo tee /etc/apt/sources.list.d/ddev.sources >/dev/null

    # Update package information and install DDEV
    sudo apt-get update && sudo apt-get install -y ddev

    # One-time initialization of mkcert
    mkcert -install
    ```

    ??? tip "Prefer to run as a script?"
        Create a script file, then run it:

        ```bash
        cat > /tmp/install-ddev.sh << 'SCRIPT'
        #!/usr/bin/env bash
        set -euo pipefail
        sudo true
        sudo apt-get update && sudo apt-get install -y curl
        sudo install -m 0755 -d /etc/apt/keyrings
        curl -fsSL https://packages.ddev.com/public/gpg.key | sudo tee /etc/apt/keyrings/ddev.asc > /dev/null
        sudo chmod a+r /etc/apt/keyrings/ddev.asc
        sudo rm -f /etc/apt/keyrings/ddev.gpg /etc/apt/sources.list.d/ddev.list
        printf "Types: deb\nURIs: https://packages.ddev.com/public/deb/ubuntu\nSuites: stable\nComponents: main\nSigned-By: /etc/apt/keyrings/ddev.asc\n" | sudo tee /etc/apt/sources.list.d/ddev.sources >/dev/null
        sudo apt-get update && sudo apt-get install -y ddev
        mkcert -install
        SCRIPT
        ```

        Review the script, then run it: `bash /tmp/install-ddev.sh`

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ??? "Do you still have an old version after installing or upgrading?"
        If `ddev --version` still shows an older version than you installed or upgraded to, use `which -a ddev` to find out where another version of the `ddev` executable must be installed. See the ["Why Do I Have An Old DDEV" FAQ](../usage/faq.md#why-do-i-have-an-old-ddev).

    ??? "Need to remove a previously-installed variant?"
        If you previously used DDEV’s [install script](#install-script), you can remove that version:

        ```
        sudo rm -f /usr/local/bin/ddev /usr/local/bin/mkcert
        ```

        If you previously [installed DDEV with Homebrew](#homebrew), you can run `brew unlink ddev` to get rid of the Homebrew version.

    ### Fedora, Red Hat, etc.

    ```bash
    # Ensure sudo credentials are cached for copy/paste of this block
    sudo true

    # Add DDEV releases to your package repository
    echo '[ddev]
    name=ddev
    baseurl=https://packages.ddev.com/public/rpm/any-distro/any-version/$basearch
    gpgkey=https://packages.ddev.com/public/gpg.key
    gpgcheck=1
    repo_gpgcheck=1
    enabled=1' | sed 's/^ \+//' | sudo tee /etc/yum.repos.d/ddev.repo >/dev/null

    # Install DDEV
    sudo dnf install -y --refresh ddev

    # One-time initialization of mkcert
    mkcert -install
    ```

    ??? tip "Prefer to run as a script?"
        Create a script file, then run it:

        ```bash
        cat > /tmp/install-ddev.sh << 'SCRIPT'
        #!/usr/bin/env bash
        set -euo pipefail
        sudo true
        printf "[ddev]\nname=ddev\nbaseurl=https://packages.ddev.com/public/rpm/any-distro/any-version/\$basearch\ngpgkey=https://packages.ddev.com/public/gpg.key\ngpgcheck=1\nrepo_gpgcheck=1\nenabled=1\n" | sudo tee /etc/yum.repos.d/ddev.repo >/dev/null
        sudo dnf install -y --refresh ddev
        mkcert -install
        SCRIPT
        ```

        Review the script, then run it: `bash /tmp/install-ddev.sh`

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ### openSUSE

    ```bash
    # Ensure sudo credentials are cached for copy/paste of this block
    sudo true

    # Add DDEV’s GPG key
    sudo rpm --import https://packages.ddev.com/public/gpg.key

    # Add DDEV releases to your package repository
    echo '[ddev]
    name=ddev
    baseurl=https://packages.ddev.com/public/rpm/any-distro/any-version/$basearch
    gpgkey=https://packages.ddev.com/public/gpg.key
    gpgcheck=1
    repo_gpgcheck=1
    enabled=1
    autorefresh=1' | sed 's/^ \+//' | sudo tee /etc/zypp/repos.d/ddev.repo >/dev/null

    # Install DDEV
    sudo zypper --non-interactive install ddev

    # One-time initialization of mkcert
    mkcert -install
    ```

    ??? tip "Prefer to run as a script?"
        Create a script file, then run it:

        ```bash
        cat > /tmp/install-ddev.sh << 'SCRIPT'
        #!/usr/bin/env bash
        set -euo pipefail
        sudo true
        sudo rpm --import https://packages.ddev.com/public/gpg.key
        printf "[ddev]\nname=ddev\nbaseurl=https://packages.ddev.com/public/rpm/any-distro/any-version/\$basearch\ngpgkey=https://packages.ddev.com/public/gpg.key\ngpgcheck=1\nrepo_gpgcheck=1\nenabled=1\nautorefresh=1\n" | sudo tee /etc/zypp/repos.d/ddev.repo >/dev/null
        sudo zypper --non-interactive install ddev
        mkcert -install
        SCRIPT
        ```

        Review the script, then run it: `bash /tmp/install-ddev.sh`

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ### Arch Linux

    We maintain the [ddev-bin](https://aur.archlinux.org/packages/ddev-bin/) package in AUR for Arch-based systems including Arch Linux, EndeavourOS and Manjaro. Install with `yay` or your AUR tool of choice.

    ```bash
    # Install DDEV
    yay -S ddev-bin

    # One-time initialization of mkcert
    mkcert -install
    ```

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ### Homebrew

    ```bash
    # Install DDEV using Homebrew
    brew install ddev/ddev/ddev

    # One-time initialization of mkcert
    mkcert -install
    ```

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    <!-- we’re using HTML here to customize the #install-script-linux anchor -->
    <h3 id="install-script-linux">Install Script<a class="headerlink" href="#install-script-linux" title="Permanent link">¶</a></h3>

    The [install script](https://github.com/ddev/ddev/blob/main/scripts/install_ddev.sh) is another option. It downloads, verifies, and sets up the `ddev` executable:

    ```bash
    # Download and run the install script
    curl -fsSL https://ddev.com/install.sh | bash
    ```

    For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).

    ??? "Need a specific version?"
        Use the `-s` argument to specify a specific stable or prerelease version:

        ```bash
        # Download and run the script to install DDEV v1.24.10
        curl -fsSL https://ddev.com/install.sh | bash -s v1.24.10
        ```

    ??? "Do you still have an old version after installing or upgrading?"
        If `ddev --version` still shows an older version than you installed or upgraded to, use `which -a ddev` to find out where another version of the `ddev` executable must be installed. See the ["Why Do I Have An Old DDEV" FAQ](../usage/faq.md#why-do-i-have-an-old-ddev).

=== "Windows"

    ## Windows

    DDEV on Windows uses an installer that supports three configurations — pick the one that fits you:

    | Mode | Best for | Requires |
    |---|---|---|
    | **Docker CE inside WSL2** (recommended) | Most users, best performance | WSL2 |
    | **Docker Desktop / Rancher Desktop with WSL2** | Already have Docker Desktop or Rancher Desktop installed | WSL2 + Docker Desktop or Rancher Desktop |
    | **Traditional Windows** | PowerShell/Git Bash workflow | Docker Desktop or Rancher Desktop (no separate WSL2 distro needed) |

    ### Step 1: Install WSL2

    In PowerShell, run:

    ```powershell
    # Install WSL2; reboot if prompted, then continue:
    wsl --install --no-distribution

    # Update WSL2 if previously installed:
    wsl --update
    ```

    Create an Ubuntu or other Debian-based WSL2 distro (skip if you're using Traditional Windows). Ubuntu is recommended:

    ```powershell
    # You'll be asked to set a username and password for the distro:
    wsl --install Ubuntu-26.04 --name DDEV
    ```

    !!!tip "\"DDEV\" is just a suggested name — use any name you like."

    !!!tip "Other Debian-based distros also work"
        The DDEV installer supports Ubuntu and Debian and has been tested with Kali Linux and eLxr. If you prefer one of those, substitute its name, for example `wsl --install Debian --name DDEV`.

    Verify the "DDEV" distro is set as default:

    ```powershell { .no-copy }
    > wsl -l -v
      NAME                   STATE           VERSION
    * DDEV                   Stopped         2
    ```

    ### Step 2: Install DDEV

    Download the installer — make sure to pick the right architecture:

    <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 1rem; text-align: center;">
    [Download for AMD64 :material-microsoft-windows:<br>(Intel/AMD) :material-download:](https://ddev.com/download/ddev_windows_amd64_installer.exe "For computers with Intel or AMD processors (most common)"){ .md-button .md-button--primary }
    [Download for ARM64 :material-microsoft-windows:<br>(Snapdragon) :material-download:](https://ddev.com/download/ddev_windows_arm64_installer.exe "For computers with ARM processors like Qualcomm Snapdragon"){ .md-button .md-button--primary }
    </div>

    - **AMD64 (x86-64)**: Most traditional Windows PCs (Intel/AMD processors)
    - **ARM64**: Windows on ARM devices like Microsoft Surface Pro X, Surface Pro 9 (5G), or other ARM-based Windows devices

    !!!tip "Check your system architecture"
        Not sure which architecture you have? Open PowerShell and run: `$env:PROCESSOR_ARCHITECTURE`. It will show `AMD64` or `ARM64`. Alternatively, in WSL2/Ubuntu run `uname -m` which shows `x86_64` for AMD64 or `aarch64` for ARM64.

    Run the installer and select your mode. For WSL2 modes, the installer will display all detected Debian-based WSL2 distros (Ubuntu, Debian, Kali, eLxr, etc.) and prompt you to select one. The installer will automatically configure DDEV for your chosen Docker provider. If you run the wrong installer for your architecture, it will detect the mismatch and direct you to download the correct one.

    ??? tip "Install using WinGet"
        [WinGet](https://learn.microsoft.com/en-us/windows/package-manager/winget/) can download and launch the installer interactively:

        ```powershell
        winget install --interactive DDEV
        ```

        For silent/automated installation with specific options, use `--override` to pass installer flags:

        ```powershell
        # WSL2 with Docker CE and specified distro, silently
        winget install DDEV --silent --override '/docker-ce /distro=DDEV'
        ```

        If WinGet picks up an old version (which can happen when DDEV was previously installed with the Windows installer), uninstall all versions first:

        ```powershell
        winget uninstall DDEV --all-versions
        ```

    ??? tip "Install using Chocolatey (Traditional Windows AMD64 only)"
        [Chocolatey](https://chocolatey.org/) has had DDEV support for years and remains an option for Traditional Windows on AMD64:

        ```powershell
        choco install ddev
        ```

    ??? tip "Installer in Silent Mode"
        The Windows installer supports silent mode for automated installations and testing:

        ```bash
        # WSL2 with Docker CE and specified distro
        ./ddev_windows_amd64_installer.exe /S /docker-ce /distro=DDEV

        # WSL2 with Docker Desktop and specified distro
        ./ddev_windows_amd64_installer.exe /S /docker-desktop /distro=Ubuntu

        # Traditional Windows (requires Docker Desktop/Rancher Desktop)
        ./ddev_windows_amd64_installer.exe /S /traditional

        # Get help with all options
        ./ddev_windows_amd64_installer.exe /help
        ```

        The `/S` flag makes the installation completely silent. Use `/distro=<name>` to specify your WSL2 distribution name (required for WSL2 options).

        Silent mode skips `mkcert -install`, because it opens a confirmation dialog. Until you run it, browsers show certificate warnings for DDEV's HTTPS URLs. Run it once in PowerShell after the installation, and accept the dialog:

        ```powershell
        mkcert -install
        ```

    ??? "Manual Installation"

        ### Windows Manual Installation

        If you prefer to install DDEV manually on WSL2, these techniques can be used to install on a non-Ubuntu distro, and can be adapted for Yum-based or ArchLinux-based distros as well:

        1. In PowerShell, run `mkcert.exe -install` and follow the prompt to install the Certificate Authority.
        2. In PowerShell, run `$env:CAROOT="$(mkcert -CAROOT)"; setx CAROOT $env:CAROOT; If ($Env:WSLENV -notlike "*CAROOT/up:*") { $env:WSLENV="CAROOT/up:$env:WSLENV"; setx WSLENV $Env:WSLENV }`. This will set WSL2 to use the Certificate Authority installed on the Windows side, so your Windows-side browser can trust it.
        3. In PowerShell, run `wsl --update` to make sure you have a current WSL version.
        4. In PowerShell, run `wsl --install <distro-type> --name DDEV`, for example `wsl --install Debian --name DDEV`. This will install the WSL2 distro for you. (The name "DDEV" is just a suggestion; you can use any name you like.)
        5. **Docker CE:** Follow the instructions in the [Linux install section here](docker-installation.md#linux) to install Docker CE and DDEV. In addition, `sudo apt-get install -y docker-ce ddev ddev-wsl2` (or the equivalent `dnf` or other package manager commands).
        6. **Docker Desktop for Windows (if used, this is not preferred):**
            * Download and install the installer from [docker.com](https://www.docker.com/products/docker-desktop/). Choose the WSL2-based configuration. Start Docker Desktop. It may prompt you to log out and log in again, or reboot.
            * Go to Docker Desktop’s *Settings* → *Resources* → *WSL integration* → *enable integration for your distro*. Now `docker` commands will be available from within your WSL2 distro.
        7. Double-check your distro: `echo $CAROOT` should show something like `/mnt/c/Users/<you>/AppData/Local/mkcert`
        8. Check that Docker is working inside Ubuntu (or your distro) by running `docker ps` in the distro.
        9. Open the WSL2 terminal, for example `Debian` from the Windows start menu.
        10. In WSL2, run `mkcert -install`.
        11. Note that the older manual [PowerShell script](https://github.com/ddev/ddev/blob/main/scripts/install_ddev_wsl2_docker_inside.ps1) may be instructional if you’re setting up a non-Ubuntu distro. It has been replaced by the Windows installer, but could be adapted for other distros. Pass `-Distro <name>` when running it.

        !!!note "Path to certificates"
            If you get the prompt `Installing to the system store is not yet supported on this Linux`, you may need to add `/usr/sbin` to the `$PATH` so that `/usr/sbin/update-ca-certificates` can be found.

    ### Step 3: Start working in WSL2

    *(Skip if using Traditional Windows.)*

    Open your distro from the Start menu (or run `wsl` in PowerShell) to get a Linux terminal. Run all `ddev` commands here — never in PowerShell or Git Bash.

    **Store your [projects](../project.md) inside WSL2** (e.g. `/home/<username>/projects`), not on `C:\` drive (`/mnt/c` in WSL2) — faster and avoids permission issues.

    From Windows Explorer: **Linux → DDEV → home → \[username\]**.

    !!!note "Custom hostnames"
        Custom hostnames with a non-default [TLD](../configuration/config.md#project_tld) (non `ddev.site`) are managed via the Windows hosts file at `C:\Windows\System32\drivers\etc\hosts`, not within WSL2.

    ??? "What if my browser (especially Firefox) doesn’t trust `https` URLs?"
        DDEV uses [mkcert](https://github.com/FiloSottile/mkcert) to generate a local certificate authority (CA), and `mkcert -install` registers it with most browsers automatically. Firefox and some other browsers manage their own certificate stores and require a manual import.

        To diagnose certificate trust issues, run `ddev utility tls-diagnose`.

        To manually import the CA: run `mkcert.exe -CAROOT` to find the directory containing `rootCA.pem`, then import that file via your browser’s certificate manager (usually under Security settings → View Certificates → Authorities → Import).

        See [Configuring Browsers](configuring-browsers.md) for full details.

=== "Coder"

    ## DDEV Coder Workspaces

    [coder.ddev.com](https://coder.ddev.com) is a hosted service of the DDEV Foundation that gives you a DDEV environment in your browser, built on [Coder](https://coder.com). Each workspace has its own Docker daemon, with DDEV, Git, Composer, Node.js and VS Code for Web already installed, so you don't install anything on your computer.

    !!!note "Who can use it"
        coder.ddev.com is for members of organizations that sponsor DDEV, members of the `ddev` GitHub organization, and individual contributors whose [access request](https://docs.coder.ddev.com/getting-started/access/) is approved. You sign in with GitHub.

    Use the **freeform** template for your own projects. It runs any project type DDEV supports, and one workspace can run several projects:

    1. [Create a freeform workspace](https://coder.ddev.com/templates/coder/freeform/workspace?mode=manual). In **DDEV project names**, list the names of the DDEV projects you plan to run, or leave it empty for one project named after the workspace.
    2. Click **VS Code** on the workspace page and open a terminal.
    3. Clone or create your project, then connect it to the workspace once and start it:

        ```bash
        ddev config --project-name=my-site
        ddev coder-setup
        ddev start
        ddev launch
        ```

    !!!warning "Project names must match"
        The name you pass to `ddev config --project-name` must be one of the **DDEV project names**, or the workspace name if you left that list empty. Otherwise the site has no working URL. `ddev coder-setup` warns about this.

    !!!note "Use the workspace URLs, not `*.ddev.site`"
        Each project gets its own HTTPS URL, which `ddev launch` and `ddev describe` show. `*.ddev.site` URLs only work inside the workspace.

    See the [freeform documentation](https://docs.coder.ddev.com/freeform/) for multiple projects, framework recipes and sharing a site.

    ??? "Other ways to use DDEV on Coder"
        - **Drupal issues and contrib projects:** the [Drupal issue picker](https://start.coder.ddev.com/drupal-issue) creates a drupal-core or drupal-contrib workspace with the site installed and the issue fork branch checked out.
        - **A clean Drupal core checkout:** the [guided Drupal core form](https://start.coder.ddev.com/drupal-core) sets up the 10.x, 11.x or main branch with no issue fork.
        - **Your own Coder server:** the same templates run on any Coder deployment with Sysbox. See [Self-Hosting](https://docs.coder.ddev.com/self-hosting/overview/).

        The [DDEV Coder Workspaces documentation](https://docs.coder.ddev.com/) covers all of these.

=== "Codespaces"

    ## GitHub Codespaces

    You can use DDEV in remote [GitHub Codespaces](https://github.com/features/codespaces) without having to run Docker locally; you only need a browser and an internet connection.

    Start by creating a `.devcontainer/devcontainer.json` file in your GitHub repository:

    ```json
    {
        "image": "mcr.microsoft.com/devcontainers/base:debian-13",
        "features": {
            "ghcr.io/devcontainers/features/docker-in-docker:2": {
                "version": "latest",
                "moby": false
            },
            "ghcr.io/ddev/ddev/install-ddev:latest": {}
        },
        "forwardPorts": [8080, 8025, 8143],
        "portsAttributes": {
            "8080": { "label": "web" },
            "8025": { "label": "Mailpit" },
            "8143": { "label": "XHGui" }
        }
    }
    ```

    The `install-ddev` feature automatically configures the environment and sets up DDEV for use in Codespaces. `forwardPorts` lists the router ports of the project's web server, Mailpit and XHGui, so Codespaces forwards them even when DDEV starts before the editor connects.

    If the apt package predates [devcontainer router support](https://github.com/ddev/ddev/pull/9327), use a HEAD build before starting the project. [Use a DDEV HEAD build](#use-a-ddev-head-build)

    Launch your repository in Codespaces:

    ![Create a codespace from a GitHub repository](../../images/codespaces-launch.png){ style="display: block; margin-inline: auto; max-width: min(100%, 400px);" }

    ![GitHub Codespaces setting up the new codespace](../../images/codespaces-setting-up.png){ style="display: block; margin-inline: auto; max-width: min(100%, 400px);" }

    DDEV is now available within your new codespace instance:

    ![Terminal in the new codespace with DDEV available](../../images/codespaces-hello-screen.png){ style="display: block; margin-inline: auto;" }

    Run `ddev config` to [start a new blank project](./../project.md) - or [install a CMS](./../quickstart.md).

    Run `ddev start` if there is already a configured DDEV project in your repository.

    **Troubleshooting**:

    If there are errors after restarting a codespace, use `ddev restart` or `ddev poweroff`.

    You can also use the commands

    - "Codespaces: Rebuild container"
    - "Codespaces: Full rebuild container" (Beware: database will be deleted)

    via the [Visual Studio Code Command Palette](https://docs.github.com/en/enterprise-cloud@latest/codespaces/codespaces-reference/using-the-vs-code-command-palette-in-codespaces):

    - <kbd>⌘</kbd> + <kbd>SHIFT</kbd> + <kbd>P</kbd> on a Mac
    - <kbd>CTRL</kbd> + <kbd>SHIFT</kbd> + <kbd>P</kbd> on Windows/Linux
    - from the Application Menu, click View > Command Palette (Firefox)

    If you need DDEV-specific assistance or have further questions, see [support](./../support.md).

    Your updated `devcontainer.json` file may differ depending on your project, but you should have `install-ddev` in the `features` section.

    !!!note "Normal Linux installation also works"
        You can also install DDEV as if it were on any normal [Linux installation](#linux).

    ### Docker integration

    Add the [Docker-in-Docker feature](https://github.com/devcontainers/features/tree/main/src/docker-in-docker) to `features` when using the Debian 13 base image. Set `"moby": false` so the feature installs Docker CE. [The feature's Microsoft Moby packages are unavailable for Debian 13](https://github.com/devcontainers/features/blob/main/src/docker-in-docker/NOTES.md#os-support).

    ### URLs and the router

    Codespaces forwards each port under its own URL, like `https://<codespace-name>-8080.app.github.dev`. DDEV shows these URLs in `ddev start`, `ddev describe`, `ddev list` and `ddev launch`, and `DDEV_PRIMARY_URL` inside the containers is the codespace URL of the project.

    The DDEV router works as usual, except that its default ports in a devcontainer are 8080 for HTTP and 8443 for HTTPS. The project is at router port 8080, Mailpit at 8025, XHGui at 8143, and add-ons and [`web_extra_exposed_ports`](./../configuration/config.md#web_extra_exposed_ports) at their own router HTTP ports. Add any of those ports you use to `forwardPorts`, or forward them in the **Ports** panel. The router HTTPS ports aren't used, since Codespaces provides HTTPS.

    To name an add-on port in the **Ports** panel, add a `portsAttributes` entry for its router port. For [phpMyAdmin](https://github.com/ddev/ddev-phpmyadmin), add `"8036": { "label": "phpMyAdmin" }` to `portsAttributes` and add `8036` to `forwardPorts` to always forward it. Use the devcontainer port (`8036`), even if VS Code assigns a different local port.

    On upgrade, DDEV treats the old global router ports 80 and 443 as defaults and uses 8080 and 8443. Set the router ports in the project's `.ddev/config.yaml` if it needs 80 or 443. If you omit `ddev-router`, keep forwarding the project's direct web port, which defaults to 80.

    Codespaces sends requests with `Host: localhost:<port>`, so in Codespaces DDEV adds `localhost` to the project's hostnames. The router then sets the `Host` and `X-Forwarded-*` headers to the codespace URL, so the application builds links and redirects with that URL.

    Forwarded ports are private by default: only you can open them, after signing in to GitHub. Make a port public or share it with your organization in the **Ports** panel.

    A codespace is meant for one project. A second project would claim the same router ports, and `ddev start` warns about it. To run more than one, give each project its own [`router_http_port`](./../configuration/config.md#router_http_port), [`mailpit_http_port`](./../configuration/config.md#mailpit_http_port), and [`xhgui_http_port`](./../configuration/config.md#xhgui_http_port), and forward those ports. Give each project its own [`host_db_port`](./../configuration/config.md#host_db_port) as well, since the database defaults to host port 3306 in a devcontainer.

    To use different URLs, set [`external_url_template`](./../configuration/config.md#external_url_template).

    ### Other devcontainers

    The `install-ddev` feature also works in devcontainers outside Codespaces, like VS Code's [Dev Containers](https://code.visualstudio.com/docs/devcontainers/containers) on your own computer. There DDEV shows `http://localhost:<port>` URLs, which is where VS Code forwards each port, and routes `localhost` to the project in the same way. Use the same `forwardPorts`. The router uses port 8080 because VS Code can't forward a container's port 80 to port 80 on your computer without administrator rights.

    ### Default environment variables

    Codespace instances already provide some [default environment values](https://docs.github.com/en/codespaces/developing-in-codespaces/default-environment-variables-for-your-codespace). You can inherit and inject them in your `.ddev/config.yaml`:

    ```yaml
    web_environment:
        - CODESPACES
        - CODESPACE_NAME
        - GITHUB_CODESPACES_PORT_FORWARDING_DOMAIN
    ```

    ### Advanced usage via devcontainer.json

    A lot more customization is possible via the [`devcontainer.json`-configuration](https://containers.dev/implementors/json_reference/). You can install Visual Studio Code extensions by default or run commands automatically.

    #### postCreateCommand

    The [`postCreateCommand`](https://containers.dev/implementors/json_reference/) lets you run commands automatically when a new codespace is launched. DDEV commands are available here.

    The event is triggered on: fresh creation, rebuilds and full rebuilds. `ddev poweroff` is used in this example to avoid errors on rebuilds since some Docker containers are kept.

    You usually want to use a separate bash script to do this, as docker [might not yet be available when the command starts to run](https://github.com/devcontainers/features/issues/780).

    ```json
    {
        "image": "mcr.microsoft.com/devcontainers/base:debian-13",
        "features": {
            "ghcr.io/devcontainers/features/docker-in-docker:2": {
                "version": "latest",
                "moby": false
            },
            "ghcr.io/ddev/ddev/install-ddev:latest": {}
        },
        "forwardPorts": [8080, 8025, 8143],
        "portsAttributes": {
            "8080": { "label": "web" },
            "3306": { "label": "database" },
            "8025": { "label": "Mailpit" },
            "8143": { "label": "XHGui" }
        },
        "postCreateCommand": "bash .devcontainer/setup_project.sh"
    }
    ```

    The `install-ddev` feature provides its own `postCreateCommand` to verify DDEV installation. User-provided commands run after the feature's commands.

    ```bash
    #!/usr/bin/env bash
    set -ex

    wait_for_docker() {
      while true; do
        docker ps > /dev/null 2>&1 && break
        sleep 1
      done
      echo "Docker is ready."
    }

    wait_for_docker

    # download images beforehand, optional
    ddev utility download-images

    # avoid errors on rebuilds
    ddev poweroff

    # start ddev project automatically
    ddev start -y

    # further automated install / setup steps, e.g.
    ddev composer install
    ```

    To check for errors during the `postCreateCommand` action, use the command

    - "Codespaces: View creation log”

    via the [Visual Studio Code Command Palette](https://docs.github.com/en/enterprise-cloud@latest/codespaces/codespaces-reference/using-the-vs-code-command-palette-in-codespaces):

    - <kbd>⌘</kbd> + <kbd>SHIFT</kbd> + <kbd>P</kbd> on a Mac
    - <kbd>CTRL</kbd> + <kbd>SHIFT</kbd> + <kbd>P</kbd> on Windows/Linux
    - from the Application Menu, click View > Command Palette (Firefox)

    ![Codespaces creation log](../../images/codespaces-creation-log.png){ style="display: block; margin-inline: auto;" }

    #### Use a DDEV HEAD build

    The `install-ddev` feature installs the stable apt package. To try the latest available CI build from `main`, run these commands inside the devcontainer:

    ```bash
    ddev utility download-ddev --head
    export PATH="$HOME/tmp/ddev-download-ddev/main:$PATH"
    ddev --version
    ```

    To use HEAD for automated project setup, put the download and `PATH` commands before the first DDEV command in `.devcontainer/setup_project.sh`. The `PATH` change applies to that script and its child processes. In a separate terminal, run the `export` again to use the downloaded build.

=== "Manual"

    ## Manual

    DDEV is a single executable, so installation on any OS is a matter of copying the `ddev` executable for your architecture into the appropriate system path on your machine.

    * Download and extract the latest [DDEV release](https://github.com/ddev/ddev/releases) for your architecture.
    * Move `ddev` to `/usr/local/bin` with `mv ddev /usr/local/bin/` (may require `sudo`), or another directory in your `$PATH` as preferred.
    * Run `ddev` to test your installation. You should see DDEV’s command usage output.
    * As a one-time initialization, run `mkcert -install`, which may require your `sudo` password.

        If you don’t have `mkcert` installed, download the [latest release](https://github.com/FiloSottile/mkcert/releases) for your architecture and `sudo mv <downloaded_file> /usr/local/bin/mkcert && sudo chmod +x /usr/local/bin/mkcert`.

    * For unusual browsers and situations that don't automatically support the `mkcert` certificate authority, [configure your browser](configuring-browsers.md).
