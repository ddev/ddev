# DDEV GUI (Experimental)

The DDEV GUI app manages DDEV projects in a window of its own, with a menu in the system tray or macOS menu bar. From the window you can start, stop, and restart projects, open their sites and Mailpit, and follow what each action prints.

!!!warning "Experimental"
    The GUI app is experimental. Its features and behavior may change, and it has no update check of its own; it updates when DDEV does.

[`ddev gui`](../usage/commands.md#gui) opens the app, and `ddev gui --browser` opens the same interface in your browser instead.

The app contains no DDEV code. It runs `ddev gui --desktop` from the `ddev` you already have, so the window, the tray, and your terminal always show the same projects and use the same version of DDEV.

## Installing

=== "macOS"

    ```bash
    brew trust ddev/ddev
    brew install ddev/ddev/ddev
    ```

    The app comes with `ddev`, and `ddev gui` opens it. `brew trust` lets Homebrew load `ddev`'s dependencies from the `ddev/ddev` tap. Homebrew doesn't list the app in Applications. To add it there, run:

    ```bash
    ln -s "$(brew --prefix)/opt/ddev/bin/DDEV.app" /Applications/
    ```

    Use `ddev-edge` in place of `ddev` in that path if you installed `ddev-edge`. You can instead download `ddev-gui_macos-universal.v<version>.zip` from a [DDEV release](https://github.com/ddev/ddev/releases).

    A Homebrew install with `--HEAD` doesn't include the app, so `ddev gui` opens the interface in your browser unless the app is in Applications. To get the latest `main` build with the app, run [`ddev utility download-ddev --head`](../usage/commands.md#utility-download-ddev).

    The [install script](../install/ddev-installation.md#install-script) also installs `/Applications/DDEV.app`.

=== "Windows"

    The [DDEV Windows installer](../install/ddev-installation.md#windows) installs the app for every installation type, traditional Windows and WSL2. It needs the WebView2 runtime, which Windows 11 includes.

=== "Linux"

    Install `ddev-gui` from DDEV's package repository, which also installs `ddev`:

    ```bash
    # Debian and Ubuntu
    sudo apt-get install ddev-gui
    # Fedora
    sudo dnf install ddev-gui
    ```

    On Arch Linux, EndeavourOS, and Manjaro, install the [ddev-gui-bin](https://aur.archlinux.org/packages/ddev-gui-bin/) package from AUR, which needs `ddev-bin`:

    ```bash
    yay -S ddev-bin ddev-gui-bin
    ```

    The [install script](../install/ddev-installation.md#install-script-linux) installs the app as `/usr/local/bin/ddev-gui`, with a desktop entry in `/usr/local/share/applications`. It skips the app on WSL2, where `ddev gui` uses the Windows app. It warns about missing GTK and WebKitGTK libraries, and on Ubuntu 24.04 and later it uses `sudo` to add the AppArmor profile that the app's sandbox needs.

    The app needs GTK 4 and WebKitGTK 6, as in Ubuntu 24.04 or Debian 13 and later. The tray icon needs a StatusNotifierItem host: Ubuntu's GNOME and KDE Plasma have one, and GNOME elsewhere needs the AppIndicator extension.

## Starting and Quitting

Run `ddev gui` in a terminal, or start the app as you start any other: from the Applications folder, the Start Menu (**DDEV** → **DDEV GUI (experimental)**), or your desktop's launcher. On macOS, if you installed DDEV with Homebrew, first [add the app to Applications](#installing).

`ddev gui` selects the project in the current directory, and `ddev gui my-project` selects `my-project`; either way, it says which app shows the window. If the app is already running, its window comes forward with that project selected. The running app keeps the `ddev` it started with, so after you upgrade or rebuild `ddev`, the window shows a warning, and `ddev gui` warns when the running app still uses another `ddev`. Quit the app and run `ddev gui` again to use the new `ddev`. In WSL2, `ddev gui` opens the Windows app with the projects of that distro. If `ddev gui` cannot find the app, or runs in an SSH session or a Linux session without a display, it opens the interface in your browser and says why.

`ddev gui` looks for the app next to `ddev`, then in `/Applications` and `~/Applications` on macOS, or on `PATH` on Linux and Windows. To use a copy elsewhere, set `DDEV_GUI_APP` to its path:

```bash
DDEV_GUI_APP=~/Downloads/DDEV.app ddev gui
```

The tray menu opens the window, starts or stops all projects, and powers off DDEV. Closing the window keeps the app running in the tray. To show the window again, choose **Open DDEV** in the tray menu, or on Windows and KDE Plasma click the tray icon, which also hides the window again. In GNOME, a click opens the menu. Launching the app again, or running `ddev gui`, also shows its window. Without a tray, as in GNOME without the AppIndicator extension, closing the window quits the app.

A dot on the tray icon shows what DDEV is doing: yellow while an action runs or a project starts, green while a project runs, red when DDEV cannot start or list the projects, such as when Docker is not running, and none when all projects are stopped. The window says what went wrong. On macOS the dot is next to the icon in the menu bar.

To quit, choose **Quit DDEV app** in the tray menu, or in the app's **⋯** menu. If an action such as a project start is still running, the app asks first, since quitting stops that action.

When an action ends while the window is in the background, the app shows a notification. On macOS, builds from pull requests and `make gui` are not signed with DDEV's certificate, and macOS shows no notifications for them.

=== "macOS"

    The menu is in the menu bar, and the app has a Dock icon. Start it with `ddev gui`. If the app is in Applications, you can also start it from there, or from a terminal:

    ```bash
    open /Applications/DDEV.app
    # Quit it
    osascript -e 'quit app "DDEV"'
    ```

    **Open folder** opens the project in Finder. The app runs the `ddev` next to it, as Homebrew installs them. Without one there, as with the install script, it finds `ddev` on your login shell's `PATH`, since apps started from the Finder get a minimal `PATH`.

=== "Windows"

    The tray icon is in the notification area of the taskbar, possibly under the **^** overflow. Click it to show or hide the window, or right-click it for the menu. From PowerShell:

    ```powershell
    & "$env:LOCALAPPDATA\Programs\DDEV\ddev-gui.exe"
    # Quit it
    Stop-Process -Name ddev-gui
    ```

    **Open folder** opens the project in File Explorer. With DDEV in WSL2, see [Using DDEV in WSL2](#using-ddev-in-wsl2).

=== "Linux"

    Start the app from your desktop's launcher, or from a terminal:

    ```bash
    ddev-gui &
    # Quit it
    pkill -x ddev-gui
    ```

    **Open folder** opens the project with `xdg-open`, which needs `xdg-utils`. The tray icon needs a StatusNotifierItem host, and notifications need a desktop session bus.

    If a closed window does not come back, as has happened on Ubuntu on arm64, quit the app from the tray and start it again.

## Using the Window

The window opens on a start page, unless `ddev gui` selected a project. It names the running projects, and shows DDEV's tip of the day, the latest posts of the [DDEV blog](https://ddev.com/blog/), how close DDEV's [sponsors](https://ddev.com/sponsor) are to the monthly goal, and links to these docs. The app reads the blog's feed from ddev.com, and leaves the posts out when it can't reach it. **Start page** at the top of the project list returns to it. Important notices from DDEV, the ones `ddev start` shows, appear under the top bar on every page. A notice you dismiss comes back after 20 hours, and new notices appear within an hour while the app is open.

Above a project's tabs, **Open site**, **Mailpit**, and **Open folder** open what they name. The editor button opens the project in VS Code, and its arrow switches it to PhpStorm, which the button then remembers. The **⋯** button holds the rarer actions: snapshots, updating add-ons, and **Delete**. In the project list, a project shows buttons to open its site and stop it, or to start it, when you point at it. Right-click it for a menu with the same actions as above. A **?** next to a heading links to the docs about it, and the project type links to its [quickstart](../quickstart.md).

To start or stop several projects at once, Ctrl+click (Cmd+click on macOS) or Shift+click them in the list, or tick the box that shows when you point at one. The page then offers **Start**, **Stop**, and **Restart** for all of them. **Start all**, **Stop all**, and **Power off** at the top act on every project.

When Docker is not running, the window says so and still lists your projects, as `ddev list` does, with an `unknown` status. Actions that need Docker wait until it is back, but **Open folder** and the editor buttons still work. The projects' status returns within seconds after Docker starts, without restarting the app.

The arrow keys move between the start page, the shared services, and the projects in the list, and `/` goes to the filter. The filter, like the add-on name on the **Add-ons** tab, matches letters in order, as `ddev tui` does, so `dr11` finds `drupal11`, and it allows for a typo, so `rediss` finds `ddev/ddev-redis`. The add-on list shows such letter matches only when no name holds what you typed, or a typo of it.

**Shared services**, or a click on the status at the top, shows the router and the SSH agent that all projects share: their health, the router's configuration problems, a link to the Traefik dashboard, the `docker exec` command that opens a shell in each, and their logs.

The **Activity** panel at the bottom shows what each action prints, as it prints it. Click its bar to open or close it. The × next to a finished action removes it from the list, and **Clear history** removes every finished action. A running action stays until it ends.

## Using DDEV in WSL2

When DDEV runs in WSL2, the GUI app runs on Windows and uses `ddev` inside your WSL2 distro:

* Start it from the Start Menu: **DDEV** → **DDEV GUI (experimental)**. The installer's shortcut names the distro you chose during installation, which need not be your default distro. You can also run `ddev gui` inside WSL2. It opens the Windows app with that distro's projects, and the app runs the `ddev` on the distro's login `PATH`. It finds the app on the Windows `PATH` or in `%LOCALAPPDATA%\Programs\DDEV`, and otherwise opens your Windows browser.
* Your projects stay in WSL2, and the window shows their Linux paths, such as `/home/you/my-site`. To add a project, enter its Linux path.
* **Open site** and **Mailpit** open your Windows browser. **Open folder** opens File Explorer at the project's `\\wsl.localhost\` path, and **Open in VS Code** opens the project in a VS Code window connected to WSL.
* The window reaches `ddev gui --desktop` in WSL2 through localhost forwarding, which is on by default.
* Quitting the app also stops `ddev gui --desktop` inside WSL2.

If you start `ddev-gui.exe` without the Start Menu shortcut, it chooses which `ddev` to use:

1. A `ddev.exe` in the same folder as `ddev-gui.exe`, as a traditional Windows installation puts it.
2. Otherwise, `ddev` in your default WSL2 distro.

A `ddev.exe` left in `%LOCALAPPDATA%\Programs\DDEV` from an earlier traditional installation therefore takes priority over WSL2. Use the Start Menu shortcut, delete that `ddev.exe`, or name the distro yourself:

```powershell
& "$env:LOCALAPPDATA\Programs\DDEV\ddev-gui.exe" --wsl-distro Ubuntu
```

Run `wsl --list` to see your distros' names.

## Which `ddev` the App Uses

**About DDEV**, in the tray menu or the **⋯** menu at the top of the window, shows the versions of the app and of DDEV, where the app is, the `ddev` it runs, and the output of `ddev version`, which you can copy for a bug report. When `ddev gui` starts the app outside WSL2, the app runs that same `ddev`. Otherwise, outside WSL2, the app looks for `ddev` in this order:

1. The `DDEV_BINARY` environment variable, when it is set.
2. On Windows, the `ddev.exe` next to the app, or `ddev` in WSL2, as described in [Using DDEV in WSL2](#using-ddev-in-wsl2).
3. The `ddev` in the same folder as the app, or next to `DDEV.app` on macOS. If a `ddev` on your `PATH` links to it, as with Homebrew, the app runs it through that link, so it keeps working after an upgrade.
4. The first `ddev` on your login shell's `PATH`.
5. The places DDEV's installers use: `/opt/homebrew/bin` and `/usr/local/bin` on macOS, and `/usr/bin`, `/usr/local/bin`, and Homebrew's directory on Linux.

On Windows, `DDEV_GUI_MODE=native` or `DDEV_GUI_MODE=wsl` overrides step 2.

## Troubleshooting

If the app cannot start `ddev gui --desktop`, it shows a "DDEV cannot start" dialog with what `ddev` printed, and on Windows it quits when you close the dialog. Common causes:

* `ddev gui` is unknown: the `ddev` the app found is older than the app. [Upgrade DDEV](../install/ddev-upgrade.md).
* `command not found`, or WSL cannot run `bash`: the WSL2 distro the app used has no DDEV installed, or is not a Linux distro you use, such as `docker-desktop`. Use the Start Menu shortcut, or pass `--wsl-distro` with the right distro.
