# Blackfire Profiling

DDEV has built-in [Blackfire](https://www.blackfire.io/) integration for profiling PHP from the browser or the command line.

## Basic Blackfire Usage (Using Browser Plugin)

1. Create a [Blackfire](https://www.blackfire.io/) account. (Free Blackfire accounts are no longer available; see [Blackfire pricing](https://www.blackfire.io/pricing/).)
2. Install the Chrome or Firefox [browser plugin](https://blackfire.io/docs/profiling-cookbooks/profiling-http-via-browser).
3. From Blackfire’s control panel, get the Server ID, Server Token, Client ID, and Client Token from your Account → Credentials or environment.
4. Put the credentials in the global `$HOME/.ddev/.env.web.local` file (see [global env files](../configuration/environment-variables.md#global-env-files)). It is outside every project, and `$HOME/.ddev/.gitignore` ignores it:

    ```bash
    ddev dotenv global set .ddev/.env.web.local --blackfire-server-id=<id> --blackfire-server-token=<token> --blackfire-client-id=<id> --blackfire-client-token=<token>
    ```

    To use different credentials for one project, run the same command as `ddev dotenv set .ddev/.env.web.local ...` in that project. This file is gitignored, and it overrides the global file.

5. [`ddev start`](../usage/commands.md#start).
6. [`ddev blackfire on`](../usage/commands.md#blackfire) to enable, `ddev blackfire off` to disable, `ddev blackfire status` to see status.
7. With Blackfire enabled, you can use the [browser extension](https://blackfire.io/docs/profiling-cookbooks/profiling-http-via-browser).

## Profiling with the Blackfire CLI

The Blackfire CLI is built into the web container, so you don’t need to install it yourself.

1. Set the `BLACKFIRE_SERVER_ID`, `BLACKFIRE_SERVER_TOKEN`, `BLACKFIRE_CLIENT_ID`, and `BLACKFIRE_CLIENT_TOKEN` environment variables in `$HOME/.ddev/.env.web.local`, as in step 4 above:

    ```bash
    ddev dotenv global set .ddev/.env.web.local --blackfire-server-id=<id> --blackfire-server-token=<token> --blackfire-client-id=<id> --blackfire-client-token=<token>
    ```

2. [`ddev start`](../usage/commands.md#start).
3. `ddev blackfire on`.
4. Click the “Blackfire” browser extension to profile.

## Examples of Using the Blackfire CLI

* `ddev blackfire on` and `ddev blackfire off`
* [`ddev exec blackfire curl https://<yoursite>.ddev.site`](../usage/commands.md#exec)
* `ddev exec blackfire run drush st`
* `ddev exec blackfire curl https://<yoursite>.ddev.site`
* [`ddev ssh`](../usage/commands.md#ssh) and use the Blackfire CLI as described in [Profiling HTTP Requests with the CLI](https://blackfire.io/docs/profiling-cookbooks/profiling-http-via-cli).
