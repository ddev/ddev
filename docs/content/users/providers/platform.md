# Upsun Fixed (Platform.sh) Integration

DDEV provides integration with the [Upsun "Fixed" Website Management Platform (formerly Platform.sh)](https://fixed.docs.upsun.com/), which allows Upsun Fixed users to quickly download and provision a project from Upsun in a local DDEV-managed environment.

!!!tip
    Consider using `ddev add-on get ddev/ddev-upsun` ([ddev-upsun](https://github.com/ddev/ddev-upsun)) for more complete Upsun Fixed integration.

DDEV’s Upsun Fixed integration pulls databases and files from an existing Upsun/Platform.sh-style site/environment into your local system so you can develop locally.

## Upsun Fixed (Platform.sh) Global Configuration

You need to obtain and configure an API token first. This is only needed once.

1. Login to the Upsun Dashboard and go to *Account* → *API Tokens*. Create an API token DDEV can use.
2. Put the API token in the global `$HOME/.ddev/.env.web.local` file (see [global env files](../configuration/environment-variables.md#global-env-files)). It is outside every project, and `$HOME/.ddev/.gitignore` ignores it:

    ```bash
    ddev dotenv global set .ddev/.env.web.local --platformsh-cli-token=abcdeyourtoken
    ```

    !!!tip "What if I have more than one API token?"
        To use a different token for one project, put it in the project’s `.ddev/.env.web.local` file. This file is gitignored, and it overrides the global file:

        ```bash
        ddev dotenv set .ddev/.env.web.local --platformsh-cli-token=abcdeyourtoken
        ```

## Upsun Fixed/Platform.sh Per-Project Configuration

1. Check out the site and configure it with [`ddev config`](../usage/commands.md#config). You'll want to use [`ddev start`](../usage/commands.md#start) and make sure the basic functionality is working.
2. You can optionally add `PLATFORM_PROJECT` and `PLATFORM_ENVIRONMENT` variables to your project, or rely on automatic derivation when possible.

    * Automatic derivation (no action required):

        * If your repository contains `.platform/local/project.yaml` with an `id:` key, DDEV will derive `PLATFORM_PROJECT` from that file.
        * If your local Git branch name corresponds to the Platform.sh environment name, DDEV will derive `PLATFORM_ENVIRONMENT` from the current Git branch.
        * In typical setups where both `.platform/local/project.yaml` and a matching Git branch exist, you do not need to set `PLATFORM_PROJECT` or `PLATFORM_ENVIRONMENT` manually.

    * Manual configuration (only if automatic derivation is not suitable): put the values in the project’s `.ddev/.env.web` file. It holds no secret, so you can commit it and share it with your team:

        ```bash
        ddev dotenv set .ddev/.env.web --platform-project=abc12def34567 --platform-environment=main
        ```

    For more information about how to set environment variables for containers and services see [Environment Variables](../configuration/environment-variables.md).

3. Run [`ddev restart`](../usage/commands.md#restart).
4. Run `ddev pull platform`. After you agree to the prompt, the current upstream databases and files will be downloaded.
5. Optionally use `ddev push platform` to push local files and database to Upsun Fixed. The [`ddev push`](../usage/commands.md#push) command can potentially damage your production site, so we don't recommend using it.

### Managing Multiple Apps

If your environment contains more than one app, add the `PLATFORM_APP` variable to the project’s `.ddev/.env.web` file:

```bash
ddev dotenv set .ddev/.env.web --platform-app=app
```

### Managing Multiple Databases

If your project has only one database, it will automatically be pulled into and pushed from DDEV’s `db` database.

If your project has multiple databases, they’ll all be pulled into DDEV with their respective remote names. You can optionally designate a *primary* to use DDEV’s default `db` database, which may be useful in some cases—particularly if you’ve been using the default solo-database behavior and happened to add another one to your project.

You can designate the primary database using the `PLATFORM_PRIMARY_RELATIONSHIP` environment variable:

```bash
ddev dotenv set .ddev/.env.web --platform-primary-relationship=main
```

You can also do the same thing by running `ddev pull platform` and using the `--environment` flag:

```bash
ddev pull platform --environment="PLATFORM_PRIMARY_RELATIONSHIP=main"
```

## Usage

* [`ddev pull platform`](../usage/commands.md#pull) will connect to Upsun Fixed to download database and files. To skip downloading and importing either file or database assets, use the `--skip-files` and `--skip-db` flags.
* To pull from a specific environment without permanently changing your project config, pass environment variables using `--environment`:

    ```bash
    ddev pull platform --environment="PLATFORM_ENVIRONMENT=main"
    ```

    You can combine multiple variables:

    ```bash
    ddev pull platform --environment="PLATFORM_PROJECT=abc12def34567,PLATFORM_ENVIRONMENT=main,PLATFORM_APP=app,PLATFORM_PRIMARY_RELATIONSHIP=main,PLATFORMSH_CLI_TOKEN=abcdeyourtoken"
    ```

* If you need to change the `platform.yaml` recipe, you can change it or copy it to suit your needs, but remember to remove the `#ddev-generated` line from the top of the file.
