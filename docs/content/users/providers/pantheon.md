# Pantheon Integration

DDEV provides configurable integration with the [Pantheon Website Management Platform](https://pantheon.io/), which allows Pantheon users to quickly download and provision a project from Pantheon in a local DDEV-managed environment.

DDEV’s Pantheon integration pulls the latest database and files backups from an existing Pantheon site/environment into your local system. The environment must already have a files backup, unless you use `--skip-files`.

## Pantheon Quickstart

If you have DDEV installed, and have an active Pantheon account with an active site, you can follow this guide to spin up a Pantheon project locally.

!!!tip "`ddev pull pantheon` fails due to Terminus version mismatch"
    See [How to Downgrade Terminus in DDEV's Web Container and Customize Other Bundled Tools](https://ddev.com/blog/ddev-bundled-tools-using-custom-versions/).

1. Get your Pantheon machine token:
    1. Log in to your Pantheon Dashboard and [Generate a Machine Token](https://pantheon.io/docs/machine-tokens/) for DDEV to use.
    2. Put the token in the global `$HOME/.ddev/.env.web.local` file (see [global env files](../configuration/environment-variables.md#global-env-files)). It is outside every project, and `$HOME/.ddev/.gitignore` ignores it:

        ```bash
        ddev dotenv global set .ddev/.env.web.local --terminus-machine-token=abcdeyourtoken
        ```

    !!!tip "What if I have more than one API token?"
        To use a different token for one project, put it in the project’s `.ddev/.env.web.local` file. This file is gitignored, and it overrides the global file:

        ```bash
        ddev dotenv set .ddev/.env.web.local --terminus-machine-token=abcdeyourtoken
        ```

2. Choose a Pantheon site and environment you want to use with DDEV. You can usually use the site name, but in some environments you may need the site ID, which is the long third component of your site dashboard URL. So if the site dashboard is at `https://dashboard.pantheon.io/sites/009a2cda-2c22-4eee-8f9d-96f017321555#dev/`, the site ID is `009a2cda-2c22-4eee-8f9d-96f017321555`.

3. For `ddev push pantheon` make sure your public SSH key is configured in Pantheon under *Account* → *SSH Keys*, and run [`ddev auth ssh`](../usage/commands.md#auth-ssh). `ddev pull pantheon` needs only the machine token.

4. Check out the project codebase from Pantheon. Enable the "Git Connection Mode" and use `git clone` to check out the code locally.

5. Configure the local checkout for DDEV using [`ddev config`](../usage/commands.md#config).

6. Put `DDEV_PANTHEON_SITE` and `DDEV_PANTHEON_ENVIRONMENT` in the project’s `.ddev/.env.web` file. It holds no secret, so you can commit it and share it with your team:

    ```bash
    ddev dotenv set .ddev/.env.web --ddev-pantheon-site=your-project --ddev-pantheon-environment=dev
    ```

    You can usually use the site name, but in some environments you may need the site ID, which is the long third component of your site dashboard URL. So if the site dashboard is at `https://dashboard.pantheon.io/sites/009a2cda-2c22-4eee-8f9d-96f017321555#dev/`, the site ID is `009a2cda-2c22-4eee-8f9d-96f017321555`.

    !!!note "Legacy Variable Names"
        The old `PANTHEON_SITE` and `PANTHEON_ENVIRONMENT` variable names are still supported for backward compatibility but are deprecated. These names conflict with Pantheon's own environment variables, which can cause applications to misidentify their runtime environment. Using `DDEV_PANTHEON_SITE` and `DDEV_PANTHEON_ENVIRONMENT` is strongly recommended.

7. Run [`ddev restart`](../usage/commands.md#restart).

8. Run `ddev pull pantheon`. DDEV will download the Pantheon database and files and bring them into the local DDEV environment. You should now be able to access the project locally.

9. Optionally use `ddev push pantheon` to push local files and database to Pantheon. The [`ddev push`](../usage/commands.md#push) command can potentially damage your production site, so we don't recommend using it.

## Existing Backups and Fresh Backups

`ddev pull pantheon` downloads the latest database backup that exists on Pantheon. If the environment has no database backup, DDEV creates one first.

To get current data, set `DDEV_PANTHEON_FRESH_BACKUP=true`. DDEV then creates a database backup and downloads it, which can take several minutes. The backup expires after one day:

```bash
ddev pull pantheon --environment=DDEV_PANTHEON_FRESH_BACKUP=true
```

Or make it the default for the project:

```bash
ddev dotenv set .ddev/.env.web --ddev-pantheon-fresh-backup=true
```

!!!warning "Backup freshness"
    Existing backups may not include the latest data, and may be months old in an environment without scheduled backups. Check your Pantheon dashboard, or run `ddev exec terminus backup:list your-project.dev --element=database`, to see when the last backup was created.

!!!note "Changed in DDEV v1.26.0"
    DDEV v1.24.8 through v1.25 made a fresh database dump by default, over a direct MySQL connection that Pantheon now blocks. `DDEV_USE_PANTHEON_BACKUP=true` is no longer needed. `DDEV_USE_PANTHEON_BACKUP=false` has the same effect as `DDEV_PANTHEON_FRESH_BACKUP=true`.

## Usage

* [`ddev pull pantheon`](../usage/commands.md#pull) will connect to Pantheon to download database and files. To skip downloading and importing either file or database assets, use the `--skip-files` and `--skip-db` flags.
* To pull from a specific environment without permanently changing your project config, pass environment variables using `--environment`:

    ```bash
    ddev pull pantheon --environment="DDEV_PANTHEON_ENVIRONMENT=dev"
    ```

    You can combine multiple variables:

    ```bash
    ddev pull pantheon --environment="DDEV_PANTHEON_SITE=your-project,DDEV_PANTHEON_ENVIRONMENT=dev,DDEV_PANTHEON_FRESH_BACKUP=true,TERMINUS_MACHINE_TOKEN=abcdeyourtoken"
    ```

* If you need to change the `pantheon.yaml` recipe, you can change it to suit your needs, but remember to remove the `#ddev-generated` line from the top of the file.
