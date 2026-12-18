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
11. Install [`winaero tweaker`](https://winaero.com/request.php?1796) and “Enable user autologin checkbox”. Set up the machine to [automatically log in on boot](https://www.cnet.com/how-to/automatically-log-in-to-your-windows-10-pc/).  Then run `netplwiz`, provide the password for the main user, uncheck the “require a password to log in”.
12. Add the path `C:\Program Files\git\bin` to the very front of the *system* environment variables. Otherwise Windows will try to use its own `bash.exe` or PowerShell.
13. Install the GitHub self-hosted runner software using the “Add New” instructions on <https://github.com/organizations/ddev/settings/actions>. When it asks if you want it as a service: yes, you do.
14. Run `.buildkite/sanetestbot.sh` to check your work.
15. Reboot the machine and do a test run. (On Windows, the machine name only takes effect on reboot.)

## macOS Signing Runner Setup

The `sign-macos` job in `main-build.yml` normally runs on a GitHub-hosted `macos-latest` runner. When GitHub has no hosted Mac for it, a release can move the job to a self-hosted runner labeled `macos-signer`, as [Release Management](release-management.md#environment-variables-required) describes.

That runner receives the Developer ID certificate and the push secrets, so it must not share a user or a machine with code from forked pull requests. Buildkite macOS testbots run such code as `testbot`, which could read the runner's registration credentials or replace the `op`, `jq`, or `getopt` that the job runs. Use one of these:

* A Mac that runs nothing else.
* A macOS virtual machine, for example with `tart`, on a testbot. The VM shares no user or files with `testbot`.

On that Mac or VM:

1. Install the tools by hand, because the job doesn't install anything on a self-hosted runner: `brew install 1password-cli gnu-getopt jq`, and Xcode or its command-line tools, which provide `codesign` and `notarytool`.
2. Install the GitHub self-hosted runner software using the “Add New” instructions on <https://github.com/organizations/ddev/settings/actions>. Give it the extra label `macos-signer`, and install it as a service.
3. Put the runner in its own runner group at <https://github.com/organizations/ddev/settings/actions/runner-groups>:
    * **Repository access:** "Selected repositories", with only `ddev/ddev`. Also check "Allow public repositories", because a runner group serves only private repositories by default.
    * **Workflow access:** "Selected workflows", with `ddev/ddev/.github/workflows/main-build.yml@refs/heads/main` and `ddev/ddev/.github/workflows/main-build.yml@refs/tags/*`. Releases build from tags, and an entry for `main` alone would keep them off the runner. GitHub's documentation doesn't say whether a ref can contain a wildcard, so check that a tag build reaches the runner before you rely on it.
4. Test it with `gh workflow run main-build.yml -R ddev/ddev --ref main -f macos_runner=self-hosted`.
