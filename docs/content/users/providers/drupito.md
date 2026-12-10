# Drupito Integration

DDEV provides integration with [Drupito](https://drupito.com), a consumer-friendly managed Drupal hosting platform, so you can pull a site's backups into a local DDEV project and push your local database and files back to Drupito as new backups.

`ddev pull drupito` downloads the site's latest database and files backups and imports them locally. `ddev push drupito` uploads the local database and files to Drupito, where each becomes a new entry in the site's backup list; nothing on the site changes until you restore one of those backups in Drupito.

## Drupito Quickstart

1. Log in to Drupito and create an API token [app.drupito.com/manage/api-tokens](https://app.drupito.com/manage/api-tokens), scoped to all of the team's sites.

    !!!tip "Scope the token to one site"
        Drupito can scope a token to one site instead. Tokens scoped to one site can be created without an expiration date, unlike global tokens.

2. Add the token to the global [`$HOME/.ddev/.env.web`](../configuration/environment-variables.md#global-env-files) file, which is outside every project and gitignored:

    ```bash
    ddev dotenv global set .ddev/.env.web --drupito-api-token=drupito_xxxxxxxx
    ```

    !!!tip "Use a token scoped to one site"
        Put the token in the project's `.ddev/.env.web.local` file, which is gitignored and overrides the global file:

        ```bash
        ddev dotenv set .ddev/.env.web.local --drupito-api-token=drupito_xxxxxxxx
        ```

3. Add the site's machine name as `DRUPITO_SITE` to the project's `.ddev/.env.web` file, which you can commit to share with your team:

    ```bash
    ddev dotenv set .ddev/.env.web --drupito-site=your_site
    ```

4. Optionally choose which backups `ddev pull drupito` uses, in the same file:

    ```bash
    ddev dotenv set .ddev/.env.web --drupito-environment=live
    ```

    | Variable | Value | Pulls |
    | --- | --- | --- |
    | `DRUPITO_ENVIRONMENT` | `live` (default) | the newest backup taken from the live environment |
    | `DRUPITO_ENVIRONMENT` | `next` | the newest backup taken from the next (aka stage) environment |
    | `DRUPITO_ENVIRONMENT` | `any` | the newest backup taken from any Drupito environment |
    | `DRUPITO_INSTANCE_ID` | an instance ID, such as `K7Q2M` | the newest backup of that instance; `DRUPITO_ENVIRONMENT` is ignored when this is passed |

    With `any`, the newest backup can be one uploaded with `ddev push`. The other options never choose an uploaded backup.

5. Run [`ddev restart`](../usage/commands.md#restart).

6. Run `ddev pull drupito` to download and import the site's latest database and files backups.

7. Optionally use `ddev push drupito` to upload your local database and files. Each upload becomes a new backup on the site; apply it to an environment using Drupito's "restore backup" feature.

## Usage

* [`ddev pull drupito`](../usage/commands.md#pull) downloads the newest database and files backups selected by `DRUPITO_ENVIRONMENT` or `DRUPITO_INSTANCE_ID`, verifies them, and imports them. To skip either part, use `--skip-files` or `--skip-db`.
* [`ddev push drupito`](../usage/commands.md#push) pushes the local database and files to Drupito as two separate backups. Nothing on the site changes; to use a pushed backup, import or restore it from the Drupito UI. After both uploads, the command waits while Drupito checks the backups, which can take a few minutes, and fails with the reason if Drupito rejects one. With `--skip-files` it does not wait, so look for the database backup in the site's backups.
* To use another site, environment or instance without changing your project config, pass `--environment`:

    ```bash
    ddev pull drupito --environment="DRUPITO_ENVIRONMENT=any"
    ```

    You can combine multiple variables:

    ```bash
    ddev pull drupito --environment="DRUPITO_SITE=other_site,DRUPITO_INSTANCE_ID=00005"
    ```

* If you need to change the `drupito.yaml` recipe, you can change it to suit your needs, but remember to remove the `#ddev-generated` line from the top of the file.

## Files Directories

Drupito's files backups can hold two top-level directories, `public-files/` and `private-files/`. DDEV maps them to the project like this:

* `public-files/` is the project's public files directory, taken from [`upload_dirs`](../configuration/config.md#upload_dirs) (`sites/default/files` for Drupal projects).
* `private-files/` is included in `ddev push drupito` only when `DRUPITO_PRIVATE_FILES_DIR` names the directory, as a project-relative path in `.ddev/.env.web` or with `--environment`. Use the same directory your `settings.php` names in `file_private_path`:

    ```bash
    ddev dotenv set .ddev/.env.web --drupito-private-files-dir=private
    ```

    On pull, storing `private-files/` is skipped when this is not configured.

Drupito does not accept symbolic links inside a files backup, so a push leaves them out.

## Limits

* Each uploaded backup must be 5 GB or smaller after compression. Limits are subject to change, see Drupito's documentation for the current value.
* API Tokens (and therefore the push & pull commands) are available for sites with a paid hosting plan.

## Debugging

Uncomment `set -x` in a stanza of `.ddev/providers/drupito.yaml` to see each step, or [`ddev ssh`](../usage/commands.md#ssh) into the web container and run the steps by hand. Error messages from the Drupito API are shown verbatim and say what to do next.
