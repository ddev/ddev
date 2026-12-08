---
search:
  boost: 2
---
# Custom Commands

Custom commands can easily be added to DDEV, to be executed on the host or in containers.

This involves adding a Bash script to the project in `.ddev/commands/host`, a specific container in `.ddev/commands/<containername>`, or globally in `$HOME/.ddev/commands` (see [global configuration directory](../usage/architecture.md#global-files)).

Example commands in `ddev/commands/*/*.example` can be copied, moved, or symlinked.

For example, [.ddev/commands/host/mysqlworkbench.example](https://github.com/ddev/ddev/blob/main/pkg/ddevapp/global_dotddev_assets/commands/host/mysqlworkbench.example) can be used to add a `ddev mysqlworkbench` command. Rename it from `mysqlworkbench.example` to `mysqlworkbench`. If you’re on macOS or Linux (or some configurations of Windows) you can `cd .ddev/commands/host && ln -s mysqlworkbench.example mysqlworkbench`.

The [`ddev mysql`](../usage/commands.md#mysql) runs the `mysql` client inside the `db` container command using this technique. See the [`ddev mysql` command](https://github.com/ddev/ddev/blob/main/pkg/ddevapp/global_dotddev_assets/commands/db/mysql).

## Notes for All Command Types

* The command filename is not what determines the name of the command. That comes from the “Usage” doc line (`## Usage: commandname`).
* To confirm that your custom command is available, run `ddev -h` and look for it in the list.

## Host Commands

To provide host commands, place a Bash script in `.ddev/commands/host`. For example, a PhpStorm launcher to make the `ddev phpstorm` command might go in `.ddev/commands/host/phpstorm` with these contents. The `OSTypes` and `HostApp` annotations are optional, but are useful to prevent the command from showing up if it's not useful to the user.

```bash
#!/usr/bin/env bash

## Description: Open PhpStorm with the current project
## Usage: phpstorm
## Example: "ddev phpstorm"
## OSTypes: darwin
## HostApp: PhpStorm

# Example is macOS-specific, but easy to adapt to any OS
open -a "$DDEV_HOST_APP" "${DDEV_APPROOT}"
```

## Container Commands

To provide a command which will execute in a container, add a Bash script to `.ddev/commands/<container_name>`, for example, `.ddev/commands/web/mycommand`. The Bash script will be executed inside the named container. For example, see the [several standard DDEV script-based web container commands](https://github.com/ddev/ddev/blob/main/pkg/ddevapp/global_dotddev_assets/commands/web).

You can run commands in custom containers as well as standard DDEV `web` and `db` containers. Use the service name, like `.ddev/commands/solr/<command>`. DDEV runs project commands from the project’s `.ddev` directory mounted at `/mnt/ddev_config`, so the service in `docker-compose.<servicename>.yaml` needs:

```yaml
    volumes:
      - .:/mnt/ddev_config
```

For example, to add a `solrtail` command that runs in a Solr service, add `.ddev/commands/solr/solrtail` with:

```bash
#!/usr/bin/env bash

## Description: Tail the main solr log
## Usage: solrtail
## Example: ddev solrtail

tail -f /opt/solr/server/logs/solr.log
```

## Global Commands

Global commands work exactly the same as project-level commands, but they need to go in your *global* `.ddev` directory. Your home directory has a `.ddev/commands` in it, where you can add host, web, or db commands, or commands for a custom service.

[`ddev start`](../usage/commands.md#start) copies the global `.ddev/commands` directory, without `host`, into every project container whose service name has a directory there. Changes to global container commands need a `ddev start` or [`ddev utility fix-commands`](../usage/commands.md#utility-fix-commands) before a project picks them up.

## Shell Command Examples

There are many examples of [global](https://github.com/ddev/ddev/tree/main/pkg/ddevapp/global_dotddev_assets/commands) and [project-level](https://github.com/ddev/ddev/tree/main/pkg/ddevapp/dotddev_assets/commands) custom/shell commands that ship with DDEV you can adapt for your own use. They can be found in your `$HOME/.ddev/commands/*` directories (see [global configuration directory](../usage/architecture.md#global-files)) and in your project’s `.ddev/commands/*` directories. There you’ll see how to provide usage, examples, and how to use arguments provided to the commands. For example, the [`xdebug` command](https://github.com/ddev/ddev/blob/main/pkg/ddevapp/global_dotddev_assets/commands/web/xdebug) shows simple argument processing and the [launch command](https://github.com/ddev/ddev/blob/main/pkg/ddevapp/global_dotddev_assets/commands/host/launch) demonstrates flag processing.

## Command Line Completion

If your custom command has a set of pre-determined valid arguments it can accept, you can use the [`AutocompleteTerms`](#autocompleteterms-annotation). For command flag completion, use the [`Flags`](#flags-annotation) annotation.

For dynamic completion, you can create a separate script with the same name in a directory named `autocomplete`.
For example, if your command is in `$HOME/.ddev/commands/web/my-command`, your autocompletion script will be in `$HOME/.ddev/commands/web/autocomplete/my-command`.

When you press tab on the command line after your command, the associated autocomplete script will be executed. The current command line (starting with the name of your command) will be passed into the completion script as arguments. If there is a space at the end of the command line, an empty argument will be included.

For example:

* `ddev my-command <tab>` will pass `my-command` and an empty argument into the autocomplete script.
* `ddev my-command som<tab>` will pass `my-command`, and `som` into the autocomplete script.

The autocomplete script should echo the valid arguments as a string separated by line breaks. You don't need to filter the arguments by the last argument string (e.g. if the last argument is `som`, you don't need to filter out any arguments that don't start with `som`). That will be handled for you before the result is given to your shell as completion suggestions.

## Environment Variables Provided

A number of environment variables are provided to these command scripts. These are generally supported, but please avoid using undocumented environment variables. Useful variables for host scripts are:

* `DDEV_APPROOT`: File system location of the project on the host
* `DDEV_DATABASE`: Database in use, in format `type:version` (example: `mariadb:11.8`)
* `DDEV_DATABASE_FAMILY`: Database "family" (example: `mysql`, `postgres`), useful for database connection URLs
* `DDEV_DOCROOT`: Relative path from approot to docroot
* `DDEV_GID`: Group ID the `web` container runs as
* `DDEV_GLOBAL_DIR`: Path to [global configuration directory](../usage/architecture.md#global-files)
* `DDEV_GOARCH`: Architecture (`arm64`, `amd64`)
* `DDEV_GOOS`: Operating system (`windows`, `darwin`, `linux`)
* `DDEV_HOSTNAME`: Comma-separated list of FQDN hostnames
* `DDEV_HOST_DB_PORT`: Localhost port of the database server
* `DDEV_HOST_HTTP_PORT`: Localhost port for HTTP on web server
* `DDEV_HOST_HTTPS_PORT`: Localhost port for HTTPS on web server
* `DDEV_HOST_MAILPIT_PORT`: Localhost port for Mailpit
* `DDEV_HOST_WEBSERVER_PORT`: Localhost port of the web server
* `DDEV_MAILPIT_HTTP_PORT`: Router Mailpit port for HTTP
* `DDEV_MAILPIT_HTTPS_PORT`: Router Mailpit port for HTTPS
* `DDEV_MAILPIT_EXTERNAL_URL`: Mailpit URL from [`external_url_template` or `external_urls`](../configuration/config.md#external_url_template), empty when neither is set
* `DDEV_MUTAGEN_ENABLED`: `true` if Mutagen is enabled
* `DDEV_PHP_VERSION`: Current PHP version
* `DDEV_PRIMARY_EXTERNAL_URL`: Primary project URL from [`external_url_template` or `external_urls`](../configuration/config.md#external_url_template), empty when neither is set
* `DDEV_PRIMARY_URL`: Primary project URL
* `DDEV_PRIMARY_URL_PORT`: Port of the primary project URL, defaults to 80 for HTTP and 443 for HTTPS
* `DDEV_PRIMARY_URL_WITHOUT_PORT`: Primary project URL without port
* `DDEV_PROJECT`: Project name, like `d8composer`
* `DDEV_PROJECT_STATUS`: Project status determined from the `web` and `db` services health, like `starting`, `running`, `stopped`, `paused`, or another status returned from Docker, including `healthy`, `unhealthy`, `exited`, `restarting`
* `DDEV_PROJECT_TYPE`: `backdrop`, `drupal`, `typo3`,`wordpress`, etc.
* `DDEV_ROUTER_HTTP_PORT`: Router port for HTTP
* `DDEV_ROUTER_HTTPS_PORT`: Router port for HTTPS
* `DDEV_SCHEME`: Scheme of primary project URL
* `DDEV_SITENAME`: Project name, like `d8composer`
* `DDEV_TLD`: Top-level project domain, like `ddev.site`
* `DDEV_UID`: User ID the `web` container runs as
* `DDEV_USER`: Username the `web` container runs as
* `DDEV_XHGUI_HTTP_PORT`: Router XHGui port for HTTP
* `DDEV_XHGUI_HTTPS_PORT`: Router XHGui port for HTTPS
* `DDEV_WEBSERVER_TYPE`: `nginx-fpm`, `apache-fpm`, `generic`

Useful variables for container scripts are:

* `CI`: The host's `CI` value, like `true` in GitHub Actions, if the host sets it when the project starts
* `DDEV_APPROOT`: Absolute path to the project files within the web container
* `DDEV_DATABASE`: Database in use, in format `type:version` (example: `mariadb:11.8`)
* `DDEV_DATABASE_FAMILY`: Database "family" (example: `mysql`, `postgres`), useful for database connection URLs
* `DDEV_DOCROOT`: Relative path from approot to docroot
* `DDEV_FILES_DIR`: *Deprecated*, first directory of user-uploaded files
* `DDEV_FILES_DIRS`: Comma-separated list of directories of user-uploaded files
* `DDEV_GID`: Group ID the `web` container runs as
* `DDEV_HOSTNAME`: Comma-separated list of FQDN hostnames
* `DDEV_MUTAGEN_ENABLED`: `true` if Mutagen is enabled
* `DDEV_PHP_VERSION`: Current PHP version
* `DDEV_PRIMARY_URL`: Primary URL for the project
* `DDEV_PRIMARY_URL_PORT`: Port of the primary project URL, defaults to 80 for HTTP and 443 for HTTPS
* `DDEV_PRIMARY_URL_WITHOUT_PORT`: Primary project URL without port
* `DDEV_PROJECT`: Project name, like `d8composer`
* `DDEV_PROJECT_TYPE`: `backdrop`, `drupal`, `typo3`,`wordpress`, etc.
* `DDEV_ROUTER_HTTP_PORT`: Router port for HTTP
* `DDEV_ROUTER_HTTPS_PORT`: Router port for HTTPS
* `DDEV_SCHEME`: Scheme of primary project URL
* `DDEV_SITENAME`: Project name, like `d8composer`
* `DDEV_TLD`: Top-level project domain, like `ddev.site`
* `DDEV_UID`: User ID the `web` container runs as
* `DDEV_USER`: Username the `web` container runs as
* `DDEV_VERSION`: Version of the currently running `ddev` binary
* `DDEV_WEBSERVER_TYPE`: `nginx-fpm`, `apache-fpm`, `generic`
* `IS_DDEV_PROJECT`: If `true`, PHP is running under DDEV

## Annotations Supported

Custom commands support various annotations in the header for providing additional information to the user.

### `Description` Annotation

`Description` should briefly describe the command in its help message.

Usage: `## Description: <command-description>`

Example: `## Description: my great custom command`

### `Usage` Annotation

`Usage` should explain how to use the command in its help message.

Usage: `## Usage: <command-usage>`

Example: `## Usage: commandname [flags] [args]`

### `Example` Annotation

`Example` should demonstrate how the command might be used. Use `\n` to force a line break.

Usage: `## Example: <command-example>`

Example: `## Example: commandname\ncommandname -h`

### `Aliases` Annotation

If your command should have one or more aliases, add the `Aliases` annotation. Multiple aliases are separated by a comma:

Usage: `## Aliases: <list-of-aliases>`

Example: `## Aliases: cacheclear,cache-clear,cache:clear`

### `Flags` Annotation

!!!note "`Error: unknown flag` or `Error: unknown shorthand flag`"
    Starting with DDEV v1.24.7, unknown flags are no longer parsed when using the `Flags` annotation. To avoid errors, either list *all* supported flags explicitly or remove the `Flags` annotation.

`Flags` should explain any available flags, including their shorthand when relevant, for the help message. It has to be encoded according the following definition:

If no flags are specified, the command will have its flags parsing disabled. Global flags like `--help` will not work unless the command supports them.

You can still do `ddev help <command>` to see the command's provided usage help.

Usage: `## Flags: <json-definition>`

This is the minimal usage of a `Flags` definition:

Example: `## Flags: [{"Name":"flag","Usage":"sets the flag option"}]`

Output:

```bash
Flags:
  -h, --help[=true|false]   help for ddev
      --flag[=true|false]   sets the flag option
```

Multiple flags are separated by a comma:

Example: `## Flags: [{"Name":"flag1","Shorthand":"f","Usage":"flag1 usage"},{"Name":"flag2","Usage":"flag2 usage"}]`

Output:

```bash
Flags:
  -h, --help[=true|false]    help for ddev
  -f, --flag1[=true|false]   flag1 usage
      --flag2[=true|false]   flag2 usage
```

The following fields can be used for a flag definition:

* `Name`: the name as it appears on command line
* `Shorthand`: one-letter abbreviated flag
* `Usage`: help message
* `Type`: possible values are `bool`, `string`, `int`, `uint` (defaults to `bool`)
* `DefValue`: default value for usage message
* `NoOptDefVal`: default value, if the flag is on the command line without any options
* `Annotations`: used by cobra.Command Bash autocomplete code (see <https://github.com/spf13/cobra/blob/main/site/content/completions/bash.md>)

### `AutocompleteTerms` Annotation

If your command accepts specific arguments, and you know ahead of time what those arguments are, you can use this annotation to provide those arguments for autocompletion.

Usage: `## AutocompleteTerms: [<list-of-valid-arguments>]`

Example: `## AutocompleteTerms: ["enable","disable","toggle","status"]`

### `CanRunGlobally` Annotation

This annotation is only available for global host commands.

Use `CanRunGlobally: true` if your global host command can be safely run even if the current working directory isn't inside a DDEV project.

This will make your command available to run regardless of what your current working directory is when you run it.

This annotation will have no effect if you are also using one of the following annotations:

* `ProjectTypes`
* `DBTypes`

Example: `## CanRunGlobally: true`

### `ProjectTypes` Annotation

If your command should only be visible for a specific project type, `ProjectTypes` will allow you to define the supported types. This is especially useful for global custom commands. See [Quickstart for many CMSes](../../users/quickstart.md) for more information about the supported project types. Multiple types are separated by a comma.

Usage: `## ProjectTypes: <list-of-project-types>`

Example: `## ProjectTypes: drupal7,drupal,backdrop`

### `OSTypes` Annotation (Host Commands Only)

If your host command should only run on one or more operating systems, add the `OSTypes` annotation. Multiple types are separated by a comma. Valid types are:

* `darwin` for macOS
* `windows` for Windows
* `linux` for Linux

Usage: `## OSTypes: <list-of-os-types>`

Example: `## OSTypes: darwin,linux`

### `HostApp` Annotation (Host Commands Only)

Use `HostApp` when a host command needs a GUI app or launchable program. DDEV finds the app in standard locations and makes the path available as `$DDEV_HOST_APP`.

Usage: `## HostApp: <name>[,<name>...]`

Example: `## HostApp: Sequel Ace.app`

List multiple names when an app has several install names. DDEV checks them in order and uses the first match.

Example: `## HostApp: DBeaver,DBeaverLite,DBeaverEE,DBeaverUltimate,dbeaver,dbeaver-ce,dbeaver-le,dbeaver-ue,dbeaver-ee,io.dbeaver.DBeaverCommunity,DBeaver/dbeaver.exe,DBeaverLite/dbeaver.exe,DBeaverUltimate/dbeaver.exe,DBeaverEE/dbeaver.exe`

| OS | Locations |
| --- | --- |
| macOS | `~/Applications`, `/Applications`, `/Applications/Setapp`, `/Network/Applications` |
| Linux | `PATH`, `/snap/bin`, `/var/lib/flatpak/exports/bin`, `~/.local/share/flatpak/exports/bin` |
| Windows | `Program Files`, `Program Files (x86)`, `%LOCALAPPDATA%\Programs`, `%LOCALAPPDATA%` |
| WSL2 | The Linux locations, then `/mnt/c/Program Files`, `/mnt/c/Program Files (x86)` |

On macOS a plain name also matches `<name>.app`. On Windows it also matches `<name>.exe`. A name with a slash is treated as a relative executable path, such as `DBeaver/dbeaver.exe`. Absolute paths and paths starting with `~` are ignored, so use `HostBinaryExists` for those. The first match is exported as `$DDEV_HOST_APP`; on native Windows it is converted to Git Bash form. The match must be a regular file, except for a macOS `.app` bundle, which must be a directory. On Linux and WSL2 the file must be executable, except for a WSL2 `.exe`.

#### Assumptions and limitations

* Apps installed in arbitrary folders are not found.
* WSL2 per-user Windows installs under `AppData\Local\Programs` are not searched.
* Native Windows does not search `PATH`, and WSL2 skips Windows `PATH` entries, so apps installed only through Scoop are not found.
* The bundled `dbeaver` command supports `DBeaver`, `DBeaverLite`, `DBeaverEE`, `DBeaverUltimate`, `dbeaver`, `dbeaver-ce`, `dbeaver-le`, `dbeaver-ue`, `dbeaver-ee`, and the Linux Flatpak ID `io.dbeaver.DBeaverCommunity`.
* Users run one command, such as `ddev dbeaver`; they do not choose the installed variant.

### `HostBinaryExists` Annotation (Host Commands Only)

If your host command should only run if a particular file exists, add the `HostBinaryExists` annotation.

`HostBinaryExists` is still supported and works independently of `HostApp`.

Usage: `## HostBinaryExists: <path/to/file>`

Example: `## HostBinaryExists: /Applications/Sequel Ace.app`

### `DBTypes` Annotation

If your command should only be available for a particular database type, add the `DBTypes` annotation. Multiple types are separated by a comma. Valid types the available database types.

Usage: `## DBTypes: <type>`

Example: `## DBTypes: postgres`

### `HostWorkingDir` Annotation (Container Commands Only)

If your container command should run from the directory you are running the command in the host, add the `HostWorkingDir` annotation.

Example: `## HostWorkingDir: true`

### `ExecRaw` Annotation (Container Commands Only)

Use `ExecRaw: true` to pass command arguments directly to the container as-is.

For example, when `ExecRaw` is true, `ddev yarn --help` returns the help for `yarn`, not DDEV's help for the `ddev yarn` command.

We recommend using this annotation for all container commands. The default behavior is retained to avoid breaking existing commands.

Example: `## ExecRaw: true`

### `MutagenSync` Annotation

Use `MutagenSync: true` to ensure [Mutagen](../install/performance.md#mutagen) sync runs before and after the command (where Mutagen is enabled and the project is running).

We recommend using this annotation if your `host` or `web` command can modify, add, or remove files in the project directory.

## Known Windows Issues

### Line Endings

If you’re editing a custom command to be run in a container, it must have LF line endings and not traditional Windows CRLF line endings. Remember that a custom command in a container is a script that must execute in a Linux environment.

### Bash

Commands can’t be executed if DDEV can’t find `bash`. If you’re running inside Git Bash in most any terminal, this shouldn’t be an issue, and DDEV should be able to find `git-bash` if it’s in `C:\Program Files\Git\bin` as well. But if neither of those is true, add the directory of `bash.exe` to your `PATH` environment variable.
