# Acquia Integration

DDEV provides integration with the [Acquia Cloud Platform](https://www.acquia.com/choosing-right-acquia-cloud-platform), which allows Acquia users to quickly download and provision a project from Acquia in a local DDEV-managed environment.

DDEV’s Acquia integration pulls database and files from an existing project into your local system so you can develop locally.

## Acquia Quickstart

1. Get your Acquia API token from *Account Settings* → *API Tokens*.
2. Make sure you’ve added your SSH key to your Acquia account in *Account Settings* → *SSH Keys*.
3. Run [`ddev auth ssh`](../usage/commands.md#auth-ssh). (Typically once per DDEV session, not every pull.)
4. Put the API key and secret in the global `$HOME/.ddev/.env.web.local` file (see [global env files](../configuration/environment-variables.md#global-env-files)). It is outside every project, and `$HOME/.ddev/.gitignore` ignores it:

    ```bash
    ddev dotenv global set .ddev/.env.web.local --acquia-api-key=xxxxxxxx --acquia-api-secret=xxxxx
    ```

    !!!tip "What if I have more than one API key?"
        To use a different API key for one project, put it in the project’s `.ddev/.env.web.local` file. This file is gitignored, and it overrides the global file:

        ```bash
        ddev dotenv set .ddev/.env.web.local --acquia-api-key=xxxxxxxx --acquia-api-secret=xxxxx
        ```

5. Put `ACQUIA_ENVIRONMENT_ID` in the project’s `.ddev/.env.web` file. It holds no secret, so you can commit it and share it with your team:

    ```bash
    ddev dotenv set .ddev/.env.web --acquia-environment-id=yoursite.dev
    ```

6. Run [`ddev restart`](../usage/commands.md#restart).
7. Use `ddev pull acquia` to pull the project database and files.
8. Optionally use `ddev push acquia` to push local files and database to Acquia. Be aware that [`ddev push`](../usage/commands.md#push) is a command that can potentially damage your production site, so we don’t recommend using it.

## Usage

* [`ddev pull acquia`](../usage/commands.md#pull) will connect to the Acquia Cloud Platform to download the database and files; note that it will download the latest available backup on the requested environment, rather than use a fresh copy of the database. To skip downloading and importing either file or database assets, use the `--skip-files` and `--skip-db` flags.
* To pull from a specific environment without permanently changing your project config, pass environment variables using `--environment`:

    ```bash
    ddev pull acquia --environment="ACQUIA_ENVIRONMENT_ID=yoursite.dev"
    ```

    You can combine multiple variables:

    ```bash
    ddev pull acquia --environment="ACQUIA_ENVIRONMENT_ID=yoursite.dev,ACQUIA_API_KEY=xxxxxxxx,ACQUIA_API_SECRET=xxxxx"
    ```

* If you need to change the `acquia.yaml` recipe, you can change it to suit your needs, but remember to remove the `#ddev-generated` line from the top of the file.
