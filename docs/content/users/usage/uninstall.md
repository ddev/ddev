# Uninstalling DDEV

You can remove one DDEV project or uninstall DDEV completely.

A DDEV installation consists of:

* The self-contained `ddev` binary.
* Each project’s `.ddev` directory.
* The global `$HOME/.ddev` directory where various global items are stored. (This directory can be [moved](./architecture.md#global-files) to another location.)
* The associated Docker images, containers and volumes DDEV created.
* Any entries in `/etc/hosts`.

Please use [`ddev snapshot`](commands.md#snapshot) or [`ddev export-db`](commands.md#export-db) to make backups of your databases before deleting projects or uninstalling.

You can use [`ddev clean`](commands.md#clean) to uninstall the vast majority of things DDEV has touched. For example, `ddev clean <project>` or `ddev clean --all`.

To uninstall one project, run [`ddev delete <project>`](commands.md#delete). This removes any hostnames in `/etc/hosts` and removes your database. If you don’t want it to make a database backup/snapshot on the way down, include the `--omit-snapshot` option: `ddev delete --omit-snapshot <project>`.

To remove all DDEV-owned `/etc/hosts` entries: [`ddev hostname --remove-inactive`](commands.md#hostname).

To remove the global directories: `ddev poweroff && rm -rf $HOME/.ddev $HOME/.ddev_mutagen_data_directory`.

If you installed Docker only for DDEV and want to uninstall it with all containers and images, uninstall it for your version of Docker.

Otherwise:

* Remove Docker images from before the current DDEV release with [`ddev delete images`](commands.md#delete-images).
* Remove all DDEV Docker containers that might still exist: `docker rm $(docker ps -a | awk '/ddev/ { print $1 }')`.
* Remove all DDEV Docker images that might exist: `docker rmi $(docker images | awk '/ddev/ {print $3}')`.
* Remove all Docker images of any type (does no harm; they’ll be re-downloaded): `docker rmi -f $(docker images -q)`.
* Remove any Docker volumes: `docker volume rm $(docker volume ls | awk '/ddev|-mariadb/ { print $2 }')`.

To remove the `ddev` binary:

* Find the binary location with `which -a ddev`, you may have several binaries installed in different ways. The output will give you a general idea of how you installed it.
* On macOS or Linux with Homebrew, `brew uninstall ddev`. If you use `mkcert` for other things and it's missing afterwards, see [how to restore it](faq.md#why-is-mkcert-missing-after-a-downgrade).
* For Linux or other simple installs, remove the binary. If you used the [install script](../install/ddev-installation.md#install-script-linux), use the removal command in “Need to remove a previously-installed variant?” under [Linux installation](../install/ddev-installation.md#linux), which also removes `ddev-hostname`, `mkcert`, and the experimental GUI app. For Linux installed via apt, `sudo apt-get remove ddev`.
* On macOS, if the install script installed the experimental GUI app, or you added a link to it in Applications, remove it with `rm -rf /Applications/DDEV.app`. `brew uninstall ddev` removes the app that Homebrew installed.
* On Windows, if you used the DDEV Windows installer, use the uninstall on the Start Menu or in the “Add or Remove Programs” section of Windows Settings.

Finally, restart your computer. This stops anything DDEV left running, like the Mutagen daemon that syncs your project files.
