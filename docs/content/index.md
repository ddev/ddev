---
hide:
  - toc
---

# Get Started with DDEV

[DDEV](https://github.com/ddev/ddev) is an open source tool for launching local web development environments in minutes. It supports PHP and Node.js.

These environments can be extended, version controlled, and shared, so you can take advantage of a Docker workflow without Docker experience or bespoke configuration. Projects can be changed, powered down, or removed as easily as they’re started.

## System Requirements

=== "macOS"

    ### macOS

    Runs natively on ARM64 (Apple Silicon) and AMD64 machines.

    * macOS Sonoma (14) or higher. This is primarily driven by the available Docker providers.
    * RAM: 8GB
    * Storage: 256GB
    * [OrbStack](https://orbstack.dev/) or [Lima](https://github.com/lima-vm/lima) or [Docker Desktop](https://www.docker.com/products/docker-desktop/) or [Rancher Desktop](https://rancherdesktop.io/) or [Colima](https://github.com/abiosoft/colima)

    **Next steps:**

    *You’ll need a Docker provider on your system before you can install DDEV.*
    
    1. Install Docker with [recommended settings](users/install/docker-installation.md#macos).
    2. Install [DDEV for macOS](users/install/ddev-installation.md#macos).
    3. Launch your [first project](users/project.md) and start developing. 🚀

=== "Windows WSL2"

    ### Windows WSL2

    * RAM: 8GB
    * Storage: 256GB
    * [Docker CE](https://docs.docker.com/engine/install/ubuntu/) inside WSL2 or [Docker Desktop](https://www.docker.com/products/docker-desktop/) on the Windows side.
    * Ubuntu or an Ubuntu-derived distro is recommended, though others may work fine

    **Next steps:**

    *You’ll need a Docker provider on your system before you can install DDEV.*
    
    1. Install [DDEV for Windows](users/install/ddev-installation.md#windows).
    2. Launch your [first project](users/project.md) and start developing. 🚀

    **WSL2 in Mirrored Mode**

    If you're using Windows WSL2 with ["Mirrored" networking mode](https://learn.microsoft.com/en-us/windows/wsl/networking#mirrored-mode-networking), enable the experimental `hostAddressLoopback=true` setting.

    You can do this using the "WSL Settings" app:

    - Networking > Networking mode: set to *Mirrored*
    - Networking > Host Address Loopback: turn *On*.

    Or by creating/editing the file at `C:\Users\<you>\.wslconfig`:

    ```ini
    [wsl2]
    networkingMode=Mirrored

    [experimental]
    hostAddressLoopback=true
    ```

    **WSL2 in VirtioProxy Mode (Experimental)**

    If you're using Windows WSL2 with ["VirtioProxy" networking mode](https://learn.microsoft.com/en-us/windows/wsl/networking), DDEV supports this mode experimentally. Set your `C:\Users\<you>\.wslconfig`:

    ```ini
    [wsl2]
    networkingMode=VirtioProxy
    ```

    Then restart WSL with `wsl --shutdown`.

    !!! warning "VirtioProxy mode is experimental with significant limitations"
        VirtioProxy mode has known limitations and is poorly documented by Microsoft. On some machines it works well; on others, the WSL2 distro has no internet access at all, making tools like Composer and npm non-functional.

        When it does work: the WSL2 distro and Docker containers cannot make outgoing connections to the Windows host, so a Windows-side IDE cannot receive Xdebug connections. Run your IDE inside WSL2 via WSLg instead:

            ddev config global --xdebug-ide-location=wsl2

        Accessing DDEV sites from a Windows browser works normally. Run `ddev utility xdebug-diagnose` to check your Xdebug configuration.

        If VirtioProxy is required due to a corporate VPN (such as Netskope), see [Special Network Configurations](users/usage/networking.md#wsl2-virtioproxy-mode-netskope-and-similar-vpns). Users who can choose their setup may prefer the [Traditional Windows](index.md#traditional-windows) approach instead.

=== "Traditional Windows"

    ### Traditional Windows

    * Any recent edition of Windows Home or Windows Pro.
    * RAM: 8GB
    * Storage: 256GB
    * [Docker Desktop](https://www.docker.com/products/docker-desktop/) using the WSL2 backend

    **Next steps:**

    *You’ll need a Docker provider on your system before you can install DDEV.*
    
    1. Install Docker with [recommended settings](users/install/docker-installation.md#windows).
    2. Install [DDEV for Windows](users/install/ddev-installation.md#windows).
    3. Launch your [first project](users/project.md) and start developing. 🚀

=== "Linux"

    ### Linux

    Most distros and most versions work fine, on both AMD64 and ARM64 architectures.

    * RAM: 8GB
    * Storage: 256GB

    **Next steps:**

    *You’ll need a Docker provider on your system before you can install DDEV.*
    
    1. Install Docker with [recommended settings](users/install/docker-installation.md#linux).
    2. Install [DDEV for Linux](users/install/ddev-installation.md#linux).
    3. Launch your [first project](users/project.md) and start developing. 🚀

=== "DDEV Coder Workspaces"

    ### DDEV Coder Workspaces

    With [DDEV Coder Workspaces](https://docs.coder.ddev.com/) you don’t install anything; DDEV runs in a workspace on [coder.ddev.com](https://coder.ddev.com), and you only need a browser. Access is for DDEV sponsors and approved contributors.

    **Next steps:**

    1. Create a workspace on [coder.ddev.com](users/install/ddev-installation.md#ddev-coder-workspaces).
    2. Launch your [first project](users/project.md) and start developing. 🚀

=== "GitHub Codespaces"

    ### GitHub Codespaces

    With [GitHub Codespaces](https://github.com/features/codespaces) you don’t install anything; you only need a browser and an internet connection.

    **Next steps:**

    1. Install DDEV within [GitHub Codespaces](users/install/ddev-installation.md#github-codespaces).
    2. Launch your [first project](users/project.md) and start developing. 🚀
