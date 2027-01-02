# Maintainer Tasks, Privileges, Resources

Maintainers have extra responsibilities and privileges in the DDEV project.

## THANK YOU

We so appreciate our amazing maintainers. There are so many things to keep track of, including support, testing, test runners, improvements, and a thousand other things. This section attempts to document some of the things that maintainers need to know and do.

## Maintainer Responsibilities

Not all maintainers can do all these things at any given time, but these are the things that we hope get done in the DDEV project:

* **Support**: We try to give friendly, accurate, and timely responses to those who need help in:
    * [Issue queue](https://github.com/ddev/ddev/issues) (and discussions, etc). Please follow all in at least the ddev/ddev project. On the Watch/Unwatch button at the top of the repository, consider selecting "All Activity". Also consider this on other projects in the `ddev` organization or other projects that are in your interest area.
    * Discord: Please read everything that happens in the [DDEV Discord](https://ddev.com/s/discord) and respond to questions that you can help with.
    * Often in [Drupal Slack](https://www.drupal.org/join-slack) #ddev channel. We have tried and tried to get people over to Discord, but it's still pretty active there.
    * Other add-on repositories or related repos where we can help.
* **Test Runner and Test System Maintenance**: The testing system is complex, and most tests are end-to-end tests, which can be fragile due to design, internet problems, changes upstream, etc. When something goes wrong, we want to figure out what it is and make it better. This can include debugging or rebooting Buildkite-runners, etc.
* **Test Maintenance**: Getting great tests that tell us what we need to know without taking forever and without being fragile is a never-ending battle. Improvements are always a goal. But it's fundamental that we be able to pass tests before we add new PRs in.
* **Improve the DDEV codebase with fixes and features**: We try to listen to the community and improve based on their needs.
* **Security Best Practices**: Please make sure to remain current on all security best practices. Your GitHub login and 1Password access absolutely must be managed with 2FA. Be aware of the fact that someone who compromises your privileges could attack our entire user base. If you have any questions about best practices, let's talk and make sure we all understand what's going on.

## Appropriate Use of Privileges

* We prefer the forked-PR workflow for all code changes. There are a few cases where a branch-PR on `ddev/ddev`, but in general, to do a fix or a feature, do it on a branch on your fork, and submit it as a forked PR.
* Even though you may have privileges to do things like push directly to the default branch of a repository, it doesn't mean you should use them. The vast majority of the time you'll use the codebase the same as any other contributor. PRs make it clear both now and in the future why changes were made.
* Use clear PRs and write great issues even though you yourself may understand exactly what's going on. Remember that you may need a refresher course in what you did in a month or a year, so write a great PR description and fill in the form.
* Remember to talk about configuration changes you make with other maintainers. Don't waste their time by changing things they'll then have to discover and debug.

## Maintainer Documentation Resources

* [DDEV Developer Documentation](./index.md)
* [Maintainer Private Repository](https://github.com/ddev/maintainer-info). This has information that may be sensitive, with screencasts and tips.
* [DDEV Contributor Training](https://ddev.com/blog/contributor-training/), a series of training sessions that were recorded.
* [DDEV blog](https://ddev.com/blog)
* 1Password passwords and tokens: Maintainers should be added to the DDEV team in 1Password. This gives access to the DDEV team vault, which has tokens and passwords that are needed for various things. Please try to maintain things like tokens in there.

## Privileges Required for Maintainers

Most privileges should be granted per-developer as separate accounts. In general, we don't want to share a common login. So for example, instead of sharing a login to [developer.apple.com](https://developer.apple.com) or [buildkite.com](https://buildkite.com/ddev) each maintainer should have their own login.

There are cases like access to hosting provider integrations that have essentially no value upstream where a shared login is acceptable. And of course, tokens listed in 1Password are a type of shared login. Our hosting integrations like Acquia, Upsun, etc. should never have any valuable things to attack anyway, so these should be very low risk. However, the bad guys are always trying new things...

* **GitHub**: Maintainers should usually be added to the [DDEV organization](https://github.com/orgs/ddev/people), usually was "owner", but lesser privileges are possible, and some maintainers may want only access to the DDEV project, etc.
* **Buildkite**: Maintainers should be added to the [DDEV Buildkite organization](https://buildkite.com/organizations/ddev/users) with "maintainer" privileges. This gives access to the Buildkite pipelines and the ability to add new pipelines. Do not require "SSO" or people won't be able to get in.
* **Google Workspace**: Maintainers should usually be added to the Admin Console, have their own email `@ddev.com`, and be added to various email groups.
* **YouTube**: Channel credentials are stored in 1Password.
* **Tailscale**: Add the maintainer's login name (`<github-username>@github`) to `group:ddev-admins` in the test runner tailnet's [access policy](https://console.tailscale.com/admin/acls/file), see [Remote Access with Tailscale](buildkite-testmachine-setup.md#remote-access-with-tailscale).
* **Chrome Remote Desktop**: Fallback access to test runners. This is the test runner login ("DDEV buildkite test-runners - remotedesktop.google.com") from 1Password, but it will need to be authorized via 2FA or a backup code from 1Password.
* **CircleCI**: Maintainers automatically have some access via their GitHub team membership, but should probably get more.
* **developer.apple.com**: Add to the DDEV team there so certificates can be managed.
* **hub.docker.com**: Add user to owners team in DDEV org.
* **AUR**: Add user to Co-maintainers (account should be created first) for `ddev-bin`, `ddev-edge-bin`, `ddev-gui-bin`, and `ddev-gui-edge-bin`.
* **Packagist**: Add user to Maintainers (login with GitHub) for `ddev/ddev-test-composer-create`.
* **Chocolatey**: Add user to [Manage maintainers](https://community.chocolatey.org/packages/ddev/ManagePackageOwners).
* **Read the Docs**: Add user to [Maintainers](https://readthedocs.org/dashboard/ddev/users/).
* **Icinga monitoring system**: This is documented in [maintainer-info](https://github.com/ddev/maintainer-info).
* **Discord**: Make admin in Discord.
* **LinkedIn**: Add to the DDEV Foundation company page.
* **Bluesky**: Posting is enabled by login in 1Password.
* **Mastodon**: Posting is enabled by login in 1Password.
* **Zoho Mail** is how `ddev.com` mail is routed; currently only Randy has an account, but we should consider adding others and making sure that more than one person can maintain it.
* **Zoho CRM** is how we track contacts and send monthly emails or announcements. People involved in marketing will want to have access to this, but it will cost for additional users.
* **[1Password](https://1password.com/)**. Maintainers should be added to the DDEV team in 1Password. This gives access to the DDEV team vault, which has tokens and passwords that are needed for various things. Please try to maintain things like tokens in there.
* Acquia Cloud test account
* Upsun test accounts
* Pantheon test account
* Lagoon test account
* [monitor.ddev.com](https://monitor.ddev.com/icingaweb2/dashboard) (Test runner monitoring).
* SSH (and sudo) access to `monitor.ddev.com`
* **[developer.apple.com](https://developer.apple.com)** - Maintainers should be added to the DDEV team in the Apple Developer program, so that they can create new certificates.
* **SSH access to monitor.ddev.com**.
* **Account on pi.ddev.site**.
* **Notifications from monitor.ddev.com**.
* **Web access to monitor.ddev.com**.
* **SSH access to behind-firewall monitoring proxy**.
* **Amplitude**: Invite new user at [team management](https://analytics.amplitude.com/ddev/settings/team).

## GitHub Notifications for Organization

To receive emails from the DDEV org to a specific email like `@ddev.com`, maintainers should add it in "Settings" -> "Emails" in their GitHub account and set up routing for the organization and email in "Settings" -> "Notifications" -> "Custom routing".

GitHub does not automatically subscribe you to notifications for all repositories in an organization. Maintainers should:

* Subscribe to each repository manually by opening the repository page, clicking the "Watch" button in the top right corner, and selecting "All Activity".
* When new repositories are created or transferred, remember to subscribe to them as well.

## Watching Upstream Releases

The [Upstream release check](https://github.com/ddev/ddev/actions/workflows/upstream-check.yml) workflow runs daily. It compares upstream releases with the versions DDEV supports, and opens an [`upstream-release`](https://github.com/ddev/ddev/issues?q=label%3Aupstream-release) issue for each new one, such as a new PostgreSQL major or Node.js LTS. [`cmd/upstream-check/checks.go`](https://github.com/ddev/ddev/blob/main/cmd/upstream-check/checks.go) lists what it checks. To see the current findings without opening issues, run `go run ./cmd/upstream-check` from the repository root.

When an `upstream-release` issue opens:

* Add support in a PR that fixes the issue, or close the issue if DDEV won't support that version. The check never opens an issue with the same title again, even after it is closed.
* Most baselines are read from DDEV code, such as `nodeps.ValidPostgresVersions`, and clear themselves when DDEV adds the version. The others (Docker Engine, Podman, Composer, CMS project types) are literal values in `checks.go`, and their issues say so. Raise the value in the same PR, or the next issue still says DDEV is at the old version.

To track something new, add it to `checks.go`:

* `eolChecks()` for a product on [endoflife.date](https://endoflife.date/), compared by release cycle.
* `githubChecks()` for a GitHub repository, compared by its latest release.

Read the baseline from DDEV code when there is one, so the check clears itself.

## Watching Third-Party Repositories

The upstream release check only reports new versions. It doesn't cover bugs, deprecations, or breaking changes in minor releases, or the tools below.

Subscribe to repositories outside the organization by checking what colleagues have in their [Watched repositories](https://github.com/watching).

One important repository to watch is [`oerdnj/deb.sury.org`](https://codeberg.org/oerdnj/deb.sury.org).

It is not required to watch all activity in third-party repositories, but maintainers should consider watching the following for important updates ("Watch" -> "Custom" -> select "Releases"):

* [`abiosoft/colima`](https://github.com/abiosoft/colima)
* [`docker/compose`](https://github.com/docker/compose)
* [`goreleaser/goreleaser`](https://github.com/goreleaser/goreleaser)
* [`lima-vm/lima`](https://github.com/lima-vm/lima)
* [`rancher-sandbox/rancher-desktop`](https://github.com/rancher-sandbox/rancher-desktop)
* [`xdebug/xdebug`](https://github.com/xdebug/xdebug)

Non-GitHub resources to monitor for important updates:

* [Docker Desktop Release Notes](https://docs.docker.com/desktop/release-notes/)
* [OrbStack Release Notes](https://docs.orbstack.dev/release-notes)

## GitHub Notifications for Scheduled Workflow Runs

From GitHub documentation:

> Notifications for scheduled workflows are sent to the user who initially created the workflow. If a different user updates the cron syntax in the workflow file, subsequent notifications will be sent to that user instead. If a scheduled workflow is disabled and then re-enabled, notifications will be sent to the user who re-enabled the workflow rather than the user who last modified the cron syntax.

Some of DDEV's scheduled workflows run as a separate user named `ddevactions` (credentials are stored in 1Password), which has the `member` role with `All-repository write` access to be able to manage GitHub Actions. Notifications from this account are forwarded to the team via an email group in Google Workspace.

Other scheduled workflows run as individual maintainers, and their notifications go only to that person, not to the team. Use the steps below to check which user a workflow runs as.

These notifications are not the only check. To find add-on tests that fail or have been disabled, for example because of repository inactivity, we now rely more on [monitor.ddev.com](#monitorddevcom-use-and-maintenance).

To make a user, such as `ddevactions`, receive notifications about scheduled events, log in to GitHub as that user, then:

1. Go to the Actions tab of the GitHub repository.
2. Filter by Event: select `schedule`. (If there are none, skip this repository.)
3. Go through all the workflows and turn them off and on if they have scheduled events.
4. Repeat the same with other repositories in the organization.

How to understand who receives notifications about scheduled events:

1. Go to the Actions tab of the GitHub repository.
2. Filter by Event: select `schedule`. (If there are none, skip this repository.)
3. Go through all the workflows and open the last workflow log for the job, it will show which user triggered the event.

## monitor.ddev.com Use and Maintenance

[monitor.ddev.com](https://monitor.ddev.com) is an Icinga instance that monitors our Buildkite test runners and a few other things like [ddev.com](https://ddev.com), etc. It also monitors some of Randy's small sites, but those can be ignored.

Maintainers have a login to [the dashboard](https://monitor.ddev.com/icingaweb2/dashboard) and should receive emails when problems are discovered.

You can quickly check [the dashboard](https://monitor.ddev.com/icingaweb2/dashboard) to see the current status if you get an email notification. Sometimes the tests are flaky, and of course during power outages or internet outages there may be un-resolvable items.

## Test Runner Maintenance

* When you change things on a test runner, or you solve a problem, or reboot it, add a comment to [ddev/maintainer-info/issues/6](https://github.com/ddev/maintainer-info/issues/6) so others will know what's going on.

## Managing Forks

When other maintainers merge PRs from your fork, your branch is not deleted automatically.

To automate this:

1. Enable the "Automatically delete head branches" option in the fork repository "Settings" -> "General".
2. Invite other maintainers as collaborators in the fork repository "Settings" -> "Collaborators".

## Testing a Security Fix

GitHub blocks CI in the temporary private fork that it creates for a security advisory. Develop and test the fix in the private `ddev/ddev-security-ci` repository, where the Linux test workflows run on GitHub-hosted runners. macOS and Windows tests run on the public pull request, just before the release.

Everyone with access to `ddev/ddev-security-ci` can see every unreleased fix. To share code with an outside reporter, use the advisory's private fork.

### Test the Fix Before Disclosure

1. Keep the report, discussion, and CVE request in the GitHub advisory.
2. Use a separate clone that can't push to `ddev/ddev` by accident:

    ```bash
    git clone https://github.com/ddev/ddev ~/workspace/ddev-security
    cd ~/workspace/ddev-security
    git remote set-url --push origin DISABLED
    git remote add security git@github.com:ddev/ddev-security-ci.git
    git checkout -b <branch> origin/main --no-track
    ```

3. Commit the fix with `[skip ci]` in the message, so that a pull request there doesn't start every workflow. Then push it, and update the base branch for the pull request:

    ```bash
    git push security origin/main:refs/heads/upstream-main
    git push security --tags
    git push -u security <branch>
    ```

    The build needs the tags to work out its version. Never push a branch named `main` there, because that starts the workflows for `main`.

4. For a review, open a pull request in `ddev/ddev-security-ci` with `upstream-main` as its base.
5. Start the test workflows that matter for the fix. `[skip ci]` doesn't affect workflows started by hand:

    ```bash
    gh workflow run test-docker-rootless.yml -R ddev/ddev-security-ci --ref <branch> -f make_target=testddevapp -f testargs="-run TestName"
    gh run list -R ddev/ddev-security-ci --branch <branch>
    ```

    Leave out both `-f` options to run the default suite. Starting the same workflow again on the same branch cancels its earlier run. If the standard runner is too small, add `-f runner=<label>` with the label of a [larger runner](https://docs.github.com/en/actions/concepts/runners/github-hosted-runners).

6. If the fix depends on the operating system or Docker provider, also test it by hand on your own machine. Examples are fixes to Mutagen, file permissions, paths, `ddev-hostname`, or the installer.

These don't work in the private repository:

* `test-pull-push-providers.yml` needs secrets that the repository doesn't have.
* `test-wsl2-nat.yml` clones the repository without credentials.
* A fix that changes a `ddev-dbserver` image other than the default one waits for an image that nobody has published, then fails. Test it by hand, and don't publish the image early, because its contents can reveal the fix.

### Disclose and Release the Fix

A macOS or Windows failure can appear after the fix is public, so keep the time between the push and the release short.

1. Prepare the [release](release-management.md), and choose a time when the test runners are idle.
2. Squash the fix to one commit on current `main`. Remove `[skip ci]` and any private pull request numbers from its message.
3. Push the branch to `ddev/ddev` and open the pull request at once. **The push makes the fix public.** A branch on `ddev/ddev` starts more Buildkite pipelines than one on a fork, see [What Each Pipeline Builds](buildkite-testmachine-setup.md#what-each-pipeline-builds). Start the `main`-only pipelines by hand if the fix needs them.
4. Merge when the tests pass. For a serious vulnerability, merge when the tests that matter for the fix pass.
5. Release, then publish the advisory.
6. Delete the branch from `ddev/ddev-security-ci`.

### Working on Several Fixes

Give each fix its own branch and pull request in `ddev/ddev-security-ci`, and start each branch from current `main`. Test runs on different branches don't cancel each other. If someone should see only one of the fixes, share it in that advisory's private fork.

Release fixes together when they are ready at about the same time, change the same code, or one hints at the other:

1. Merge the branches into a temporary branch in `ddev/ddev-security-ci`, such as `test-both`, and run the tests there. Fixes that pass alone can still break each other.
2. Open a public pull request for each fix at the same time, so that each can be reverted alone. Merge them one after the other.
3. Make one release, then publish all the advisories with the same fixed version.

Don't delay an urgent fix for another one. Release it alone, then rebase the other branch onto the new `main` and run its tests again. Check that the public branch name, commit, pull request, and release notes don't mention the unreleased fix.

### Set Up the Private Repository

An organization owner does this once:

1. Create `ddev/ddev-security-ci` as a private repository, not a fork. Give access only to maintainers who handle advisories, and check that the organization's base permission doesn't give access to anyone else.
2. Check that no organization secrets, self-hosted runner groups, or unneeded GitHub Apps include the repository. Without the push secrets, the image workflows can't publish an unreleased fix.
3. Create a default branch named `ci` that holds only the test workflows to start by hand, such as `test-docker-rootless.yml`. GitHub requires them on the default branch, but runs the version on the branch you name with `--ref`. Leave out workflows with a `schedule` trigger.
4. Set an [Actions budget](https://docs.github.com/en/billing/concepts/product-billing/github-actions), because private repositories use paid minutes after the included allowance.
5. If you add a larger runner, put it in a runner group that only this repository can use.

## Skipping Tests

### Skipping Tests via Commit Message

Include these keywords in your commit message or pull request title to skip CI runs:

* `[skip buildkite]` - Skip Buildkite tests only
* `[skip github]` - Skip GitHub Actions tests only
* `[skip ci]` - Skip all tests

These keywords apply only to builds that a push or pull request starts. A Buildkite build started by hand, from the Buildkite UI or with `bk build create`, runs its tests anyway.

### Running Only Some Buildkite Pipelines

To run only some Buildkite pipelines, put `[only <pipeline> ...]` in the subject line (first line) of the commit you push, naming each pipeline by its Buildkite name, the one in its build URL:

* `[only macos-socktainer]` - Run only the socktainer pipeline
* `[only macos-socktainer macos-lima]` - Run only those two

Every other test pipeline still starts a job, but the job exits successfully within seconds, before setting up a Docker provider or running tests, so it holds a testbot only briefly. GitHub Actions still run, unless you name one of their test workflows as shown below or add `[skip github]`. `[skip buildkite]` and `[skip ci]` still skip everything.

The same tag can name GitHub test workflows, by filename without `.yml`:

* `[only test-podman-rootless]` - Run only that GitHub test workflow, and no Buildkite pipelines
* `[only test-podman-rootless macos-lima]` - Run that workflow and the Lima pipeline

This limits only the GitHub workflows whose filenames start with `test-`. Others, such as "Container tests" and "Static Validation", still run.

* Only the subject line of the pushed commit counts. A later push without the tag runs everything again, and a tag in a commit body is ignored, so squash-merging a pull request doesn't carry it into `main`.
* A pull request's title doesn't count, though it works for `[skip ci]`.
* Builds started by hand, from the Buildkite UI or with `bk build create`, ignore the tag, so you can still run a skipped pipeline.
* Any push to a pull request cancels the Buildkite builds still running for it, even a push with `[skip ci]` or `[only ...]`. Wait for a build you care about to finish before pushing again.
* A name that no pipeline answers to fails the `Only Tag` check on the pull request: it reads the
  title (which becomes the subject on `main` after a squash merge) and the head commit subject.
  The names it accepts are the ones that read the tag - the GitHub workflows that call
  `test-skip-check.yml`, and the Buildkite pipelines that source `.buildkite/lib-only.sh`. The
  `perf-*` pipelines read neither, so naming one of them is reported instead of silently running
  nothing.

### Skipping Specific Tests via `public-variables` Branch

To skip specific tests globally (including for fork PRs), edit the files directly on the
[`public-variables` branch](https://github.com/ddev/ddev/tree/public-variables/.github/public-variables) - no PR required.
Each file holds one value per line. A `#` starts a comment that runs to the end of the line, so you can say why a test is embargoed:

```text
# Robo 5.2.3 calls addCommand() on Symfony Console 6, fixed upstream but not released yet
Drupal 10
OpenMage composer  # https://github.com/OpenMage/magento-lts/issues/5836
```

#### Go tests

Pass the full Go test function name. `DDEV_EMBARGO_TESTS` is forwarded to `go test -skip` by the Makefile, so any test whose name matches the pattern is skipped automatically — no per-test code needed.

```bash
# Skip one Go test
DDEV_EMBARGO_TESTS="TestLagoonPull" make testddevapp

# Skip multiple Go tests (pipe-separated, treated as a regex alternation by go test -skip)
DDEV_EMBARGO_TESTS="TestLagoonPull|TestAcquiaPull|TestPantheonPush" make testddevapp

# Run a single test file, skipping specific tests
DDEV_EMBARGO_TESTS="TestRandString|TestFormatBytes/Large_volume" make testonefile TESTFILE=./pkg/util/utils_test.go

# Run a single test package, skipping specific tests
DDEV_EMBARGO_TESTS="TestRandString|TestDownloadFile" make testonepkg TESTPKG=./pkg/util
```

#### Bats (quickstart) tests

Patterns are matched as **case-sensitive substrings** against:

1. The bats **filename** (without `.bats`), e.g. `sveltekit` for `sveltekit.bats`
2. The **`@test` description** string

```bash
# Run all bats tests, skipping drupal (matches drupal.bats by filename)
DDEV_EMBARGO_TESTS="drupal" make quickstart-test

# Skip only the Composer test inside symfony.bats (matches the description)
DDEV_EMBARGO_TESTS="Symfony Composer" bats docs/tests/symfony.bats

# Skip all drupal tests except "Drupal CMS" (list the descriptions to skip by name)
DDEV_EMBARGO_TESTS="Drupal 12|Drupal 11 quickstart|Drupal 11 git" bats docs/tests/drupal.bats

# Mix Go and bats patterns — set in public-variables for CI; test locally with each runner separately
DDEV_EMBARGO_TESTS="TestLagoonPull|sveltekit|Symfony Composer" make testddevapp
DDEV_EMBARGO_TESTS="TestLagoonPull|sveltekit|Symfony Composer" bats docs/tests/sveltekit.bats docs/tests/symfony.bats
```

#### PHP version embargo

```bash
# Skip specific PHP versions in TestPHPConfig
DDEV_EMBARGO_PHP_VERSIONS="7.0|7.1" make testddevapp
```

#### Notes

* Manually triggered (`workflow_dispatch`) runs **skip loading the `public-variables` branch entirely** so you can verify a fix without first removing it from the embargo list. Scheduled and PR-triggered runs always load it.
* Include `[skip ci]` in the commit message when updating the embargo to avoid triggering test workflows.
* To clear an embargo, remove its line from the file on the `public-variables` branch.
* See [`.github/public-variables/README.md`](https://github.com/ddev/ddev/blob/main/.github/public-variables/README.md) for full details.
