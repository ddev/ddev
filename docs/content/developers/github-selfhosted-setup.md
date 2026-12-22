---
hide:
  - toc
search:
  boost: .2
---
# GitHub Self-Hosted Agent Setup

We are using GitHub Self-Hosted Agents for Windows and macOS testing. The build machines and agents must be set up before use.

## Windows Agent Setup

1. Create the user “testbot” on the machine. Use the password for `ddevtestbot@gmail.com`, available in 1Password.
2. In admin PowerShell, `Set-ExecutionPolicy -Scope "CurrentUser" -ExecutionPolicy "RemoteSigned"`.
3. In admin PowerShell, download and run [windows_buildkite_start.ps1](scripts/windows_buildkite_start.ps1) with `curl <url> -O windows_buildkite_start.ps1`.
4. After restart, in administrative Git Bash window, `Rename-Computer <testbot-win10(home|pro)-<description>-1`.
5. Now download and run [windows_github_agent_setup.sh](scripts/windows_github_agent_setup.sh).
6. Launch Docker. It may require you to take further actions.
7. Set up [remote access with Tailscale](buildkite-testmachine-setup.md#remote-access-with-tailscale). As a fallback, log into Chrome with the user `ddevtestbot` and enable Chrome Remote Desktop.
8. Enable `gd`, `fileinfo`, and `curl` extensions in `/c/tools/php*/php.ini`.
9. If a laptop, set the “lid closing” setting in settings to do nothing.
10. Set the “Sleep after time” setting in settings to never.
11. Run [Microsoft Sysinternals Autologon](https://learn.microsoft.com/en-us/sysinternals/downloads/autologon), enter the credentials for the main Windows user, and select **Enable** to log in automatically at startup.
12. Add the path `C:\Program Files\git\bin` to the very front of the *system* environment variables. Otherwise Windows will try to use its own `bash.exe` or PowerShell.
13. Install the GitHub self-hosted runner software using the “Add New” instructions on <https://github.com/organizations/ddev/settings/actions>. When it asks if you want it as a service: yes, you do.
14. Run `.buildkite/sanetestbot.sh` to check your work.
15. Reboot the machine and do a test run. (On Windows, the machine name only takes effect on reboot.)

## macOS Signing Runner Setup

The `sign-macos` job in `main-build.yml` normally runs on a GitHub-hosted `macos-latest` runner. When GitHub has no hosted Mac for it, a release can move the job to a self-hosted runner labeled `macos-signer`, as [Release Management](release-management.md#environment-variables-required) describes.

That runner receives the Developer ID certificate and the push secrets. A workflow changed in a forked pull request can also ask for the `macos-signer` label, and anything it leaves on the machine could read the secrets of a later signing job. So the runner is a macOS virtual machine that takes one job and is then deleted.

Run the VM, for example with `tart`, on a Mac that runs nothing else, or on a testbot under its own macOS user. Don't use the `testbot` user: Buildkite runs code from forked pull requests as `testbot`, which could change the VM's disk image.

Set up the runner group once, at <https://github.com/organizations/ddev/settings/actions/runner-groups>:

1. Create a group named `macos-signer`.
2. For **Repository access**, choose "Selected repositories", with only `ddev/ddev`. Also check "Allow public repositories", because a runner group serves only private repositories by default.
3. If the page has a **Workflow access** setting, choose "Selected workflows", with `ddev/ddev/.github/workflows/main-build.yml@refs/heads/main` and an entry for the release tag, such as `ddev/ddev/.github/workflows/main-build.yml@refs/tags/v1.25.0`. GitHub documents this setting only for Enterprise Cloud. Its documentation also says to pin a workflow like this one to a branch, so check that a tag build reaches the runner before you rely on it.

Prepare a base VM image once. Don't register a runner in it, so that the image holds no credentials:

1. Install the tools by hand, because the job doesn't install anything on a self-hosted runner: `brew install 1password-cli gnu-getopt jq`, and Xcode or its command-line tools, which provide `codesign`, `notarytool`, and `stapler`.
2. Download and unpack the GitHub self-hosted runner software, using the “Add New” instructions on <https://github.com/organizations/ddev/settings/actions>. Don't run its `config.sh` yet.

For each signing job:

1. Clone the base image and start the clone.
2. In the clone, register the runner with the token from the “Add New” page, then start it. Don't install it as a service. `--ephemeral` makes GitHub remove the runner after one job:

    ```bash
    ./config.sh --url https://github.com/ddev --token <token> --runnergroup macos-signer --labels macos-signer --ephemeral
    ./run.sh
    ```

3. Start the signing job, as [Release Management](release-management.md#environment-variables-required) describes. To test the runner, use `gh workflow run main-build.yml -R ddev/ddev --ref main -f macos_runner=self-hosted`.
4. Delete the clone when `run.sh` exits, whichever job it ran. If that job wasn't the signing job, start again with a new clone.
