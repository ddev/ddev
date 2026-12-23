---
search:
  boost: .5
---
# Release Management & Docker Images

DDEV releases are built with GoReleaser Pro in GitHub Actions.

## Release process and tools

* [GoReleaser Pro](https://goreleaser.com/pro/) is used to do the actual releasing using [.goreleaser.yml](https://github.com/ddev/ddev/blob/main/.goreleaser.yml). GoReleaser Pro is a licensed product that requires separate installation and a license key, which is in the GitHub Workflow configuration and is available in 1Password to DDEV maintainers who need it.
* The [Main Build/Release GitHub Action](https://github.com/ddev/ddev/blob/main/.github/workflows/main-build.yml) does the actual running of the GoReleaser actions and provides the needed secrets.

## GitHub Actions Required Secrets

### How to add new people to these accounts

* AUR is Arch Linux User Repository. `ddev-bin` is at `https://aur.archlinux.org/packages/ddev-bin`. The current maintainer of this is @rfay, who can add co-maintainers.
* The [chocolatey](https://community.chocolatey.org/packages/ddev/) package. Additional maintainers can be added at (login required) `https://community.chocolatey.org/packages/ddev/ManagePackageOwners`; they could then create tokens to push it.
* GitHub requires write access to this repository, either via permissions on the repository or on the org.
* Apple signing and notarization requires access to the DDEV Foundation group on `https://developer.apple.com`. It's easy enough to add additional people.
* Windows signing is an awkward process that requires a dongle. When the current signing certificate expires we definitely want the simpler approach.
* Discord
* Docker

### Environment variables required

These are normally configured in the repository environment variables.

* `AUR_EDGE_GIT_URL`: The Git URL for AUR edge (normally `ddev-edge-bin`), for example `ssh://aur@aur.archlinux.org/ddev-edge-bin.git`.
* `AUR_GUI_EDGE_GIT_URL`: The Git URL for the AUR edge GUI app (normally `ddev-gui-edge-bin`), for example `ssh://aur@aur.archlinux.org/ddev-gui-edge-bin.git`.
* `AUR_GUI_STABLE_GIT_URL`: The Git URL for the AUR stable GUI app (normally `ddev-gui-bin`), for example `ssh://aur@aur.archlinux.org/ddev-gui-bin.git`.
* `AUR_PACKAGE_NAME`: The base name of the AUR package. Normally `ddev` for production, but `ddev-test` for testing repository.
* `AUR_STABLE_GIT_URL`: The Git URL for AUR stable (normally `ddev-bin`), for example `ssh://aur@aur.archlinux.org/ddev-bin.git`.
* `CLOUDSMITH_ORG`: The organization on [Cloudsmith](https://cloudsmith.com) that receives `apt`/`yum` package pushes.
* `CLOUDSMITH_REPO`: The repository within `CLOUDSMITH_ORG` that receives package pushes, so `ddev-test/ddev` can push to a separate test repository from `ddev/ddev`.
* `DDEV_IGNORE_EXPIRING_KEYS`: If the value is `"false"` then daily tests will fail if signing keys are expiring soon, default is `"false"` on `ddev/ddev`
* `DDEV_MAX_DAYS_BEFORE_CERT_EXPIRATION`: Number of days before expiration to warn about expiring signing keys, default is `90` on `ddev/ddev`.
* `DDEV_WINDOWS_SIGN`: If the value is `"true"` then `make` will attempt to sign the Windows executables, which requires building on our self-hosted Windows runner.
* `DISABLE_NOTARIZATION`: If the value is `"true"` then notarization of macOS apps will be skipped, otherwise notarization is attempted.
* `DOCKERHUB_USERNAME`: Username for pushing to `hub.docker.com` or updating image descriptions. Usually `ddevmachinepush`.
* `DOCKER_ORG`: The organization on `hub.docker.org` to push to. Currently `ddev` on `ddev/ddev` and `ddevhq` on `ddev-test/ddev`.
* `FURY_ACCOUNT`: [Gemfury](https://gemfury.com) account that receives package pushes. `drud` on `ddev/ddev` for historical reasons, and `rfay` on `ddev-test/ddev` because that's a spare account there.
* `HOMEBREW_EDGE_REPOSITORY`: Like `ddev/homebrew-ddev-edge` but might be another repository like be `ddev-test/homebrew-ddev-edge`.
* `HOMEBREW_STABLE_REPOSITORY`: Like `ddev/homebrew-ddev` but might be another repository like `ddev-test/homebrew-ddev`.
* `MACOS_SIGNER_RUNNER`: Set it to `self-hosted` to run macOS signing and notarization on the self-hosted `macos-signer` runner, see [GitHub Self-Hosted Agent Setup](github-selfhosted-setup.md#macos-signing-runner-setup). Leave it unset to use a GitHub-hosted `macos-latest` runner. When GitHub has no hosted Mac for a run, it cancels the signing job without starting it, and the `macos-runner-hint` job says so in an annotation. Then an organization owner adds the release's tag to the runner group's workflow access. Set this variable and use **Re-run failed jobs** within a day, while the build artifacts exist. If the re-run still waits for a hosted runner, start a new run with `gh workflow run main-build.yml --ref <tag-or-branch> -f macos_runner=self-hosted`. Delete the variable afterwards: while it is set, every `main` build signs on the self-hosted runner, and builds from refs that the runner group doesn't allow wait in the queue.

### GitHub Actions Secrets Required

* `AMPLITUDE_API_KEY`: Key that enables Amplitude reporting. Environment variable for Make is `AmplitudeAPIKey`. Unfortunately, the `1password/load-secrets-action` does not work with Windows (see [issue](https://github.com/1Password/load-secrets-action/issues/46)).
* `AMPLITUDE_API_KEY_DEV`: Key that enables Amplitude reporting for development versions e.g. a PR build. Environment variable for Make is `AmplitudeAPIKey`.

### 1Password secrets required

The following “Repository secret” environment variables must be configured in 1Password:

* `AUR_SSH_PRIVATE_KEY`: Private SSH key for the `ddev-releaser` user. This must be processed into a single line, for example, `perl -p -e 's/\n/<SPLIT>/' ~/.ssh/id_rsa_ddev_releaser| pbcopy`.
* `CHOCOLATEY_API_KEY`: API key for Chocolatey.
* `DDEV_CLOUDSMITH_API_TOKEN`: API token for the `CLOUDSMITH_ORG`/`CLOUDSMITH_REPO` above.
* `DDEV_GITHUB_TOKEN`: GitHub personal token (`repo` scope, classic PAT) that gives access to create releases and push to the Homebrew repositories.
* `DDEV_MACOS_APP_PASSWORD`: Password used for notarization, see [signing_tools](https://github.com/ddev/signing_tools).
* `DDEV_WINDOWS_SIGNING_PASSWORD`: Windows signing password.
* `DOCKERHUB_TOKEN`: Token for pushing to `hub.docker.com`. or updating image descriptions.
* `FURY_TOKEN`: Push token assigned to the above Gemfury account.
* `GORELEASER_KEY`: License key for GoReleaser Pro.

The macOS Developer ID certificate and its password are stored in the
`ddev-signing` vault, not `push-secrets`. Configure the
`DDEV_SIGNING_SERVICE_ACCOUNT_TOKEN` GitHub Actions secret with a dedicated,
read-only service account that has access only to that vault. The macOS release
job downloads the certificate to a temporary file and deletes it when the job
exits.

## Publishing CI builds for download

The [main build workflow](https://github.com/ddev/ddev/blob/main/.github/workflows/main-build.yml) publishes to the `main` release in [ddev/ddev-main-builds](https://github.com/ddev/ddev-main-builds/releases). The [PR artifacts workflow](https://github.com/ddev/ddev/blob/main/.github/workflows/pr-artifacts-comment.yml) publishes to the `pr-<number>` release in [ddev/ddev-pr-builds](https://github.com/ddev/ddev-pr-builds/releases). Both jobs use a GitHub App because their workflow token has access only to `ddev/ddev`.

### Configure the GitHub App and environment

A DDEV organization owner needs to set this up once.

1. In the organization settings, open **Developer settings** > **GitHub Apps** > **New GitHub App**. Create an organization-only app named `ddev-builds-publisher` or another available name.
2. Disable the webhook. Under **Repository permissions**, grant **Contents: Read and write**. GitHub grants **Metadata: Read-only** automatically.
3. Install the app on `ddev/ddev-main-builds` and `ddev/ddev-pr-builds` only.
4. Copy the app's client ID and generate a private key on the app's settings page.
5. In `ddev/ddev`, create a GitHub environment named `builds-publish`. Under **Deployment branches and tags**, choose **Selected branches and tags** and allow only the `main` branch. Leave required reviewers unset so publishing can run for every build.
6. In that environment, set `BUILDS_APP_CLIENT_ID` as a variable. Set `BUILDS_APP_PRIVATE_KEY` as a secret with the full contents of the downloaded PEM file. Delete the local copy of the key after saving the secret.

The workflows exchange the private key for short-lived installation tokens scoped to their respective builds repositories. To rotate the key, generate a new one, update the environment secret, and revoke the old key after a successful publish.

## Creating a Release

!!!tip "This is completely automated now, so nothing needs to be done unless something goes wrong."

### Prerelease Tasks

* Create and execute a test plan.
* Run `go get toolchain@patch` and merge any change to `go.mod` into `main`. Release binaries are built with the exact Go version on the `toolchain` line, so they don't get Go security fixes until it is bumped.
* Run `make release-prep TAG=vX.Y.Z` and open a pull request with the result, so every image is rebuilt, pushed and tested under the release. See [Preparing the image tags](#preparing-the-image-tags-make-release-prep) below.
* Merge that pull request into `main` before creating the release. `pkg/versionconstants/versionconstants.go`'s image tags are plain source constants, not `-ldflags`, so a release tagged before the merge builds a binary that still names the prerelease image tags, even though the registry already has `vX.Y.Z` images under the new ones.

### Preparing the image tags: `make release-prep`

`make release-prep TAG=v1.25.4` — or bare `make release-prep`, which asks for the tag — does the source-file half of a release:

* Stamps `# ddev-release-marker: v1.25.4` into every image's `Dockerfile`, replacing any marker left by a previous release. A Dockerfile comment is stripped by the parser, so this moves the image's content hash without changing a single layer of the image it produces, which is what makes CI rebuild all of them.
* Rewrites each tag in [`pkg/versionconstants/versionconstants.go`](https://github.com/ddev/ddev/blob/main/pkg/versionconstants/versionconstants.go) to the resulting hash, and each `<TagVar>Branch` to `v1.25.4` so `ddev version` names the release.

It builds nothing and commits nothing. Commit the result and open a pull request: the [Image build](https://github.com/ddev/ddev/blob/main/.github/workflows/image-build-push.yml) workflow builds every image, publishes it under its content hash *and* under `v1.25.4` and `latest`, and the test suites then run against those exact images, before the release is cut. Nothing has to be dispatched by hand.

Open that pull request from a branch in this repository, not from a fork. `create-manifests`, the job that adds the release names, doesn't run for fork pull requests, so a release branch pushed to a fork would build every image and quietly leave `vX.Y.Z` and `latest` off. `detect` fails the run when it finds a release marker on a fork pull request, before anything is built.

`release-prep` also takes a prerelease tag (`v1.25.4-alpha1`, `-beta2`, `-rc1`), which follows exactly the same path except that `latest` is left pointing at the last stable release. No other suffix is accepted, so `git describe` output can't be stamped as a release by accident.

For a stable release, `latest` moves when that pull request builds rather than when the GitHub release is created.

The trailing `// <branch>-<hash>` comment on each tag keeps naming the branch rather than the release, because that is the alias the push actually publishes; `containers/validate-image-tag.sh` rejects an alias whose prefix is release-shaped, so a `v1.25.4-<hash>` tag never exists.

### Actual Release Creation

Published releases are [immutable](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases).
GitHub locks their assets and tags, while the title and notes remain editable.

The repository needs a one-time setup first. See [Repository Settings for Immutable Releases](#repository-settings-for-immutable-releases).

1. Merge the release-prep PR into `main`. Wait for the **Image build** workflow to publish the versioned images. Prepare the release notes in the release issue under `## Installation`.
2. On the [signed build and release workflow](https://github.com/ddev/ddev/actions/workflows/main-build.yml), click **Run workflow**, select `main`, and enter the release tag and notes issue number. Leave the previous tag blank to use the latest published stable release for a stable cut or the latest published release for a prerelease. If several comments contain notes, enter the intended comment ID.
3. Actions checks the image tags at the run's commit, renders the release notes, and verifies that all versioned images exist on Docker Hub before building and signing the packages. Open the `release-notes` and `release-candidate` artifacts on the run to review the notes, packages, SBOMs, and checksums. The version tag and release draft are still absent from GitHub.
4. A maintainer listed as a reviewer, who may be the one who started the run, selects **Review deployments** and **Approve and deploy**. If the candidate needs a correction, reject it, fix the notes or code, and start a fresh run.
5. The publish job creates the tag at the reviewed commit. GoReleaser opens a draft, uploads the reviewed files, and publishes it. The workflow then finishes the downstream publishing and provenance steps.

Check **Verify release distribution** on the workflow run before announcing the release. It verifies the published GitHub assets and checksums, the Docker Hub image tags, Homebrew formula URLs and checksums, and, for stable releases, the GUI cask and Linux packages in Cloudsmith and Gemfury. The summary also reports the outcomes of the publisher, build provenance, and devcontainer jobs. Anyone can verify a release and a downloaded asset.

```bash
gh release verify v1.25.6 --repo ddev/ddev
gh attestation verify ddev_linux-amd64.v1.25.6.tar.gz --repo ddev/ddev
```

### If Something Fails

**Before approval.** Fix the cause and start a new run. The approved workflow job is the first job that can create a version tag or draft.

**After approval, before publication.** Rerun failed jobs on the original run. The publish job uses the original candidate, accepts a tag already at the reviewed commit, and can replace assets on its own draft. If the candidate is wrong and the version is already tagged, delete any draft and release the next version. To reuse the version, a repository admin must temporarily disable every tag ruleset that blocks deletion, delete the tag, and enable the rulesets again. The release App is the only bypass actor on the `v*` ruleset, and `ddev/ddev` has another ruleset that blocks deleting any tag.

**Already published.** Use the **Verify release distribution** summary to identify failed checks or publishing steps. Finish the downstream work using the published assets, then rerun the verification job to recheck the registries. Job outcomes still reflect the original attempt unless those jobs have been rerun.

Set the repository variable `OPEN_RELEASE_DISTRIBUTION_ISSUE` to `true` to open a tracking issue when a published release fails verification. The workflow reuses an existing open issue for the same tag.

* **GoReleaser publishers**: check Homebrew formulas, AUR packages, and the Linux packages on Gemfury and Cloudsmith. Push the missing packages from the release assets.
* **Attest build provenance**: look for a warning in the job log and regenerate the attestations if needed.
* **Update the ddev-gui Homebrew cask**: run `.ci-scripts/update-gui-cask.sh` with the release tag, the published signed GUI ZIP, and the repository owner.
* **Chocolatey windows release**: build and push the package as in the release workflow.
* **Push devcontainer feature**: rerun this job if it failed on its own. If publication succeeded but its publish job failed afterward, publish the feature after completing the other distribution steps.

If a published asset is wrong, explain the issue in the release notes, remove the latest designation, and cut a corrected version.

### Repository Settings for Immutable Releases

An organization owner sets these up once in each organization that releases: `ddev` for `ddev/ddev`, and `ddev-test` for `ddev-test/ddev`. Do all of it before the first dispatch. GitHub creates a missing environment with no reviewers, so the publish job would then run without approval. A missing App setting fails the run in **Prepare release notes** or at the start of **Publish release**.

The examples use `ddev`. Replace it with `ddev-test` when setting up the test organization.

#### 1. Create the release GitHub App

Each organization needs its own App, because an organization-only App can be installed only in the organization that owns it.

1. Open the organization's GitHub Apps page, `https://github.com/organizations/ddev/settings/apps`, also reached through **Organization settings** > **Developer settings** > **GitHub Apps**. If a release App already exists there, select it and continue at step 5.
2. Select **New GitHub App**. Name it `ddev-release-publisher`, or `ddev-test-release-publisher` in `ddev-test`, or another available name. Enter `https://github.com/ddev/ddev` as the homepage URL.
3. Under **Webhook**, clear **Active**.
4. Under **Repository permissions**, set **Contents** to **Read and write**. GitHub adds **Metadata: Read-only**. Under **Where can this GitHub App be installed?**, choose **Only on this account**. Select **Create GitHub App**.
5. On the App's **General** page, note the **Client ID** near the top, under **About**. It starts with `Iv`. This is the value for `RELEASE_APP_CLIENT_ID`. Also note the **App ID**, a number such as `1234567`, for the ruleset check in step 6.
6. In the App settings sidebar, open **Credentials** > **Key pairs** and generate a new private key. The browser downloads a `.pem` file.
7. Select **Install App** in the left sidebar, then **Install** next to the organization. Choose **Only select repositories** and pick `ddev`, `homebrew-ddev`, and `homebrew-ddev-edge`.

#### 2. Create the `production-release` environment

1. In the repository, open **Settings** > **Environments** > **New environment**, at `https://github.com/ddev/ddev/settings/environments`. Name it `production-release`.
2. Check **Required reviewers** and add the maintainers who may approve releases. Leave **Prevent self-review** cleared, so the maintainer who started the run can approve it after reviewing the candidate.
3. Clear **Allow administrators to bypass configured protection rules**.
4. Under **Deployment branches and tags**, choose **Selected branches and tags** and add `main`. On `ddev-test/ddev`, add the trial branch instead.
5. Select **Save protection rules**.

#### 3. Store the client ID and private key

1. Open **Settings** > **Secrets and variables** > **Actions** > **Variables** > **New repository variable**. Add `RELEASE_APP_CLIENT_ID` with the client ID from step 1.5. It must be a repository variable, not a secret and not an environment variable, because the **Prepare release notes** job checks it before any approval.
2. Open **Settings** > **Environments** > `production-release`. Under **Environment secrets**, select **Add environment secret**. Add `RELEASE_APP_PRIVATE_KEY` and paste the whole `.pem` file, including the `BEGIN` and `END` lines.
3. Delete the downloaded `.pem` file.

Or set both with `gh`:

```bash
gh variable set RELEASE_APP_CLIENT_ID -R ddev/ddev --body Iv23liExampleClientID
gh secret set RELEASE_APP_PRIVATE_KEY -R ddev/ddev -e production-release < ~/Downloads/ddev-release-publisher.2026-12-18.private-key.pem
```

#### 4. Protect version tags

The publish job creates the version tag with the release App's token, so the App must be on the ruleset's bypass list. Without it, **Create the approved tag** fails.

1. Open **Settings** > **Rules** > **Rulesets**, at `https://github.com/ddev/ddev/settings/rules`. If a tag ruleset for `v*` already exists, open it, do steps 2 and 4, and select **Save changes**. Otherwise select **New ruleset** > **New tag ruleset**, name it `release tags`, and set **Enforcement status** to **Active**.
2. Under **Bypass list**, select **Add bypass**, search for the release App by name, such as `ddev-release-publisher`, and add it with **Always allow**. Remove any other bypass actors, such as the **Repository admin** role.
3. Under **Target tags**, select **Add target** > **Include by pattern** and enter `v*`.
4. Check **Restrict creations**, **Restrict updates**, and **Restrict deletions**. Select **Create**.

This prevents manual publication when GitHub would need to create a new tag. Users with Write access can still publish from the web UI against an existing tag. Use the Actions candidate artifacts for review and leave release drafts to the publish job.

#### 5. Enable release immutability

Open **Settings** > **General**, and under **Releases** check **Enable release immutability**.

#### 6. Check the settings

```bash
gh variable list -R ddev/ddev
# Expect RELEASE_APP_CLIENT_ID
gh secret list -R ddev/ddev -e production-release
# Expect RELEASE_APP_PRIVATE_KEY
gh api repos/ddev/ddev/environments/production-release --jq '{can_admins_bypass, rules: [.protection_rules[] | {type, prevent_self_review, reviewers: [.reviewers[]?.reviewer.login]}]}'
# Expect can_admins_bypass: false, and a required_reviewers rule that lists the release maintainers
gh api repos/ddev/ddev/rulesets --jq '.[] | select(.target == "tag") | .id'
# Note the ruleset ID, then show its details
gh api repos/ddev/ddev/rulesets/<ruleset-id> --jq '{name, enforcement, include: .conditions.ref_name.include, bypass_actors}'
# Expect enforcement: active, include: ["refs/tags/v*"], and one bypass actor with actor_type: Integration and actor_id equal to the App ID from step 1.5
```

To rotate the key, generate a new key under **Credentials** > **Key pairs**, replace `RELEASE_APP_PRIVATE_KEY`, and delete the old key after a successful release.

## Automatic Image Build and Push

Any pull request that changes `containers/` — including from a fork — is built and pushed automatically by the [Image build](https://github.com/ddev/ddev/blob/main/.github/workflows/image-build-push.yml) / [Image push](https://github.com/ddev/ddev/blob/main/.github/workflows/image-push.yml) workflow pair. See [Automatic Image Build and Push](building-contributing.md#automatic-image-build-and-push) in the contributing guide for how the flow works and why it's safe to run on fork-authored Dockerfiles.

A release no longer needs any of this. When `detect` sees a release marker in an image's `Dockerfile`, `create-manifests` publishes `vX.Y.Z` and `latest` as further names on the manifest it is already creating — the same build the release pull request's tests then run against, rather than a separate rebuild. It skips both if `vX.Y.Z` already exists in the registry, so the marker left behind after the release merges can't move a released tag onto a later build.

The two workflows below (manual `workflow_dispatch`) remain for re-pushing a specific tag by hand. Their `tag` input is optional: leave it empty and the workflow uses the tag the checkout actually needs, which is safer than retyping a content hash.

When the tag is a content hash, these workflows also publish the `<branch>-<hash>` alias next to it — the same second name the automatic flow creates — so a manual push doesn't leave a bare hash with nothing readable beside it in the registry. A `vX.Y.Z` tag is already readable and gets no alias.

A `containers/ddev-dbserver` change builds and pushes all 20 database variants (36 jobs), because they all share a single `BaseDBTag`. That variant matrix lives in `containers/ddev-dbserver/variants.txt` and is read by `variants.sh`, which also generates that directory's make targets, the automatic flow's image list, and `push-tagged-dbimage.yml`'s matrix — add a database version there and every consumer picks it up.

### One-time setup: the `image-push` GitHub Environment

Fork PRs from a contributor without push access go through a single approval, gated by the `image-push` GitHub Environment (Settings → Environments), *before* anything is built — as soon as `detect` finds an image that needs building:

1. Create the environment `image-push`.
2. Add required reviewers (the maintainers/dev team).
3. Leave `PUSH_SERVICE_ACCOUNT_TOKEN` as a repository secret. The environment gates the approval, not the secret: one job holds the approval and the build/push jobs run after it, so a run costs one approval rather than one per image, and those jobs read the repository secret — the same one the non-fork path has always used.

This approval only applies to fork PRs from a contributor without push access — checked via `author_association`. A fork PR from a maintainer's own fork (`OWNER`/`MEMBER`/`COLLABORATOR`), a push to `main`, or a same-repo PR all build and push without any approval at all, using the repository-level `PUSH_SERVICE_ACCOUNT_TOKEN` secret directly (those paths never gate on `environment:`, so this environment's protection rules don't apply to them).

When testing this on `ddev-test/ddev`, do the same steps there first, and confirm `vars.DOCKER_ORG` on that repository points at the DockerHub org used for testing.

That org is not the one `versionconstants.go` names, so a binary built from `ddev-test/ddev` asks for `ddev/ddev-webserver:vX.Y.Z` while its images were published to `ddevhq`. Set `DDEV_DOCKER_ORG` to pull them from where they actually landed:

```bash
DDEV_DOCKER_ORG=ddevhq ddev start
```

It replaces the org on the web, db, router, ssh-agent, and xhgui images, leaving upstream images like `postgres` alone, and `ddev version` shows what it resolved to. Unset, it changes nothing.

Since a job referencing an environment that doesn't exist yet gets auto-created with no protection rules (silently *not* gating), verify the environment actually has a `required_reviewers` rule before relying on it, e.g. `gh api repos/<owner>/<repo>/environments/image-push`.

## Pushing Docker Images with the GitHub Actions Workflow

The easiest way to push Docker images is to use the GitHub Actions workflow, especially if the code for the image is already in the [ddev/ddev](https://github.com/ddev/ddev) repository. For a normal container change on a pull request, you shouldn't need this — see [Automatic Image Build and Push](#automatic-image-build-and-push) above.

See [Actual Release Creation](#actual-release-creation) for creating the release itself.

You can push all images besides `ddev-dbserver` at <https://github.com/ddev/ddev/actions/workflows/push-tagged-image.yml>

You can push `ddev-dbserver` images at <https://github.com/ddev/ddev/actions/workflows/push-tagged-dbimage.yml>

A forked PR that changes a container image no longer needs any of this — see [Automatic Image Build and Push](#automatic-image-build-and-push) above. The fork-your-own-secrets workaround described in earlier versions of this doc is superseded by that flow.

* Visit `https://github.com/ddev/ddev/actions/workflows/push-tagged-image.yml`.
* Click the “Push tagged image” workflow on the left side of the page.
* Click the “Run workflow” button in the blue section above the workflow runs.
* Choose the branch to build from (usually `main`).
* Enter the image (`ddev-webserver`, etc.).
* Enter the tag that will be used in `pkg/versionconstants/versionconstants.go`. For a normal (non-release) dev change, running `make` at the repository root already builds the image locally and computes/writes this tag automatically — run `make print-image-tags` to read the exact value to enter here.

## Pushing Docker Images Manually

While it’s more error-prone, images can be pushed from the command line:

1. `docker login` with a user that has push privileges.
2. `docker buildx use multi-arch-builder || docker buildx create --name multi-arch-builder --use`.
3. `cd containers/<image>`.
4. `make push VERSION=<release_version> DOCKER_ARGS=--no-cache` for most of the images. For `ddev-dbserver` it’s `make PUSH=true VERSION=<release_version> DOCKER_ARGS=--no-cache`. There’s a [push-all.sh](https://github.com/ddev/ddev/blob/main/containers/push-all.sh) script to update all of them, but it takes forever.
5. `ddev-dbserver` images can be pushed with `make PUSH=true VERSION=<release_version> DOCKER_ARGS=--no-cache` from the `containers/ddev-dbserver` directory.

## Maintaining `ddev-dbserver` MySQL 5.7 ARM64 Images

We don't currently have a way to get `xtrabackup` for ARM64 Docker images for MySQL 5.7, so we have our own process to maintain [ddev/mysql-arm64-images](https://github.com/ddev/mysql-arm64-images), which uses Ubuntu 18.04 Docker images, where `xtrabackup` was available.

* `ddev/mysql:5.7` uses Ubuntu 18.04 as the base image, and Ubuntu 18.04 ARM64 has `mysql-server` 5.7 in it, so we can install.
* To build `ddev/mysql` (5.7) ARM64 images, follow the instructions on [ddev/mysql-arm64-images](https://github.com/ddev/mysql-arm64-images). After the files, you can push a new release and the proper images will be pushed. Since MySQL 5.7 (and Ubuntu 18.04) are EOL, it's unlikely that there will be any new minor releases.

## Actual Release Docker Image Updates

We may not build every image for every point release. If there have been no changes to `ddev-traefik-router` or `ddev-ssh-agent`, for example, we may not push those and update `pkg/version/version.go` on major releases.

But here are the steps for building:

1. If you’re bumping `ddev-dbserver` 8.0 minor release, follow the upstream [Maintaining ddev-dbserver MySQL 5.7](#maintaining-ddev-dbserver-mysql-57-arm64-images) instructions.
2. Update `pkg/version/version.go` with the correct versions for the new images, and run all the tests.

## Manually Updating Homebrew Formulas

Homebrew formulas normally update with the release process, so nothing needs to be done.

If you have to temporarily update the Homebrew formulas, you can do that with a commit to <https://github.com/ddev/homebrew-ddev> and <https://github.com/ddev/homebrew-ddev-edge>. The bottles and checksums for macOS (High Sierra) and x86_64_linux are built and pushed to the release page automatically by the release build process (see [bump_homebrew.sh](https://github.com/ddev/ddev/blob/main/.ci-scripts/bump_homebrew.sh)). Test `brew upgrade ddev` both on macOS and Linux and make sure DDEV is the right version and behaves well.

## Manually Updating Chocolatey

Normally the release process does okay with pushing to Chocolatey, but at times a failure can happen and it’s not worth doing the whole release process again.

Note that if an existing approved release is being updated you have to have a new version. So for example, if `v1.21.3` failed, you'll need to work with `v1.21.3.1`, so `make chocolatey VERSION=v1.21.3.1` below.

* Open up GitHub Codespaces and

```bash
cd /workspace/ddev
git checkout <tag>
sudo apt-get update && sudo apt-get install -y nsis
sudo .ci-scripts/nsis_setup.sh /usr/share/nsis
```

* Edit the checksum in `tools/chocolateyinstall.ps1` to match the released checksum of the `ddev-windows-installer` in `checksums.txt` of the release that is being repaired, for example, for `v1.21.3` this would be the checksum for `ddev_windows_installer.v1.21.3.exe` in [v1.21.3 checksums.txt](https://github.com/ddev/ddev/releases/download/v1.21.3/checksums.txt).
* Edit `url64` in `tools/chocolateyinstall.ps1` to be the intended actual DDEV download version - edit the version where it appears and edit the GitHub org. For example, if the actual version of DDEV to be downloaded is `v1.21.3` then put that there.

```bash
make chocolatey VERSION=<tag>
export CHOCOLATEY_API_KEY=key33333
cd .gotmp/bin/windows_amd64/chocolatey
docker run --rm -v $PWD:/tmp/chocolatey -w /tmp/chocolatey linuturk/mono-choco push -s https://push.chocolatey.org/ --api-key "${CHOCOLATEY_API_KEY}"

```

## Manually Updating AUR Repository

The AUR repository normally updates with the release process, so nothing needs to be done.

However, you can manually publish the release to [the DDEV AUR repository](https://aur.archlinux.org/packages/ddev-bin/). The README.md in the AUR Git repository (`https://aur.archlinux.org/ddev-bin.git`) has instructions on how to update, including how to do it with a Docker container, so it doesn’t have to be done on an ArchLinux or Manjaro VM.

## Manually Signing the Windows Installer

!!!tip "This is done by the release process, but the manual process is documented here."

This is done automatically by the release build on a dedicated Windows test runner (GitHub Actions runner) named `tb-win11-06`. You would need to do this process manually on that build machine or install the fob on another machine.

**After rebooting this machine, sometimes an automated reboot, and once a month when the password changes, the password for the security fob has to be re-entered or Windows signing will fail. We do this by opening up `tb-win11-06` using Chrome Remote Desktop (or manually physically opening it), opening Git Bash, and running `~/tmp/fixit.sh`, which signs and verifies a throwaway `~/tmp/junk.exe`. The point is to pop up the GUI where you enter the password (which is in 1Password).**

### Basic Instructions

1. Install the suggested [Windows SDK](https://developer.microsoft.com/en-us/windows/downloads/windows-sdk/). Only the signing component is required.
2. Add the path of the kit binaries to the Windows system PATH, `C:/Program Files (x86)/Windows Kits/10/bin/10.0.22621.0/x64/`.
3. The keyfob and Safenet Authentication Client must be installed. The best documentation for the Safenet software is at <https://support.globalsign.com/digital-certificates/manage-safeNet-eToken/safenet-drivers>. You must configure the advanced client settings to “Enable single logon” or it will require the password on each run.
4. After `make windows_amd64_install` the `ddev_windows_amd64_installer.exe` will be in `.gotmp/bin/windows_amd64/ddev_windows_amd64_installer.exe` and you can sign it with `signtool sign -fd SHA256 -tr http://timestamp.digicert.com -td SHA256 ddev_windows_amd64_installer.exe`. Always pass the timestamp server (`-tr`): without a timestamp the signature becomes invalid when the certificate expires. Check the result with `signtool verify -pa -tw ddev_windows_amd64_installer.exe`, which fails if the signature has no timestamp. Use the dash forms of the options, because Git Bash turns an argument that starts with `/` into a Windows path.
5. If you need to install the GitHub self-hosted Windows runner, do it with the instructions in project settings → Actions → Runners.
6. Currently the `actions/cache` runner does not work out of the box on Windows, so you have to install tar and zstd as described in [this issue](https://github.com/actions/cache/issues/580#issuecomment-1165839728).

!!!tip "We shouldn’t use this high-security keyfob approach to signing on the next go-around with the certs."
    It’s way too difficult to manage, and the Safenet software is atrocious.

## APT and YUM/RPM Package Management

* The `nfpms` section of [.goreleaser.yml](https://github.com/ddev/ddev/blob/main/.goreleaser.yml) builds the actual `.deb`/`.rpm` packages; `gemfury` and `cloudsmiths` each push those same built packages to their respective repository.
* The primary location for APT/YUM packages is [Cloudsmith](https://cloudsmith.com), pushed via the `cloudsmiths` section of [.goreleaser.yml](https://github.com/ddev/ddev/blob/main/.goreleaser.yml), using the `CLOUDSMITH_ORG`/`CLOUDSMITH_REPO` variables and `DDEV_CLOUDSMITH_API_TOKEN` secret.
* We provided and uploaded a custom GPG signing key to the Cloudsmith repository (backed up as `DDEV_CLOUDSMITH_SIGNING_KEY` in 1Password). This is a one-time repository setting on Cloudsmith's side, not part of the release process — Cloudsmith signs every pushed package with it automatically, and neither `.goreleaser.yml` nor the GitHub Actions workflow references it.
* Cloudsmith's [custom domain](https://help.cloudsmith.io/docs/custom-domains) `packages.ddev.com` is live and serves the same content as `dl.cloudsmith.io/public/ddev/ddev/...` (drop the `ddev/ddev` organization/repository segment, keep `public`, e.g. `packages.ddev.com/public/deb/ubuntu`, `packages.ddev.com/public/rpm/any-distro/any-version`, `packages.ddev.com/public/gpg.key`).
* Linux `apt` and `yum`/`rpm` packages are also pushed in parallel to the historical Gemfury repository using the `gemfury` section of the [.goreleaser.yml](https://github.com/ddev/ddev/blob/main/.goreleaser.yml) file. This will eventually be phased out.
* The Gemfury packages are served by [gemfury.com](https://gemfury.com/).
* The name of the organization in GemFury is `drud`, managed at `https://manage.fury.io/dashboard/drud`.
* [Randy Fay](https://github.com/rfay), [Matt Stein](https://github.com/mattstein), and [Simon Gillis](https://github.com/gilbertsoft) are authorized as owners on this dashboard.
* The `pkg.ddev.com` domain name has been used as a custom alias for the Gemfury package repositories; see `https://manage.fury.io/manage/drud/domains`. (Users do not see `drud` anywhere. Although we could have moved to a new organization for this, the existing repositories contain all the historical versions so it made sense to be less disruptive.)
* The `packages.ddev.com` and `pkg.ddev.com` `CNAME` records are managed in Cloudflare because `ddev.com` is managed there.
* The fury.io tokens are in DDEV’s shared 1Password account.

## Testing Release Creation

When significant changes are made to the `.goreleaser.yml` or related configuration, it's important to be able to test without actually deploying to `ddev/ddev/releases` of course. We have two ways to test the configuration; we can run `goreleaser` manually for simpler tests, or run a full release on `ddev-test/ddev` where needed.

### Running `goreleaser` manually to create test packages and releases

This approach is great for seeing what artifacts get created, without deploying them.

Prerequisites:

* GoReleaser Pro must be installed, see [GoReleaser installation instructions](https://goreleaser.com/install/).
* `export GORELEASER_KEY=<key>` (not needed for simple snapshot)

You can test the GoReleaser configuration and package building locally without publishing:

First, build all artifacts, as GoReleaser uses them as `prebuilt`.

```bash
make linux_amd64 linux_arm64 darwin_amd64 darwin_arm64 windows_amd64 windows_arm64 wsl_amd64 wsl_arm64
```

Then, you can use `goreleaser` to check the configuration and build packages. You must have [GoReleaser Pro](https://goreleaser.com/pro/) installed, as DDEV uses it for configuration. If you don't have it installed, see the [GoReleaser installation instructions](https://goreleaser.com/install/).

```bash
# Check configuration syntax
REPOSITORY_OWNER=ddev goreleaser check

# Build packages in snapshot mode (no publishing)
git tag <tagname> # Try to include context like PR number, for example v1.24.7-PR5824
REPOSITORY_OWNER=ddev goreleaser release --snapshot --clean
```

Built packages will appear in the `dist/` directory. You can examine package contents:

```bash
# List created packages
ls -la dist/*.{deb,rpm}

# Examine DEB package contents
dpkg-deb -c dist/ddev_*_linux_amd64.deb
dpkg-deb -c dist/ddev-wsl2_*_linux_amd64.deb  # WSL2 package

# Examine RPM package contents
rpm -qlp dist/ddev_*_linux_amd64.rpm
```

### Creating a test release on `ddev-test/ddev`

[ddev-test/ddev](https://github.com/ddev-test/ddev) is now set up for actual release testing. It has all or most of the environment variables set up already. It also acts against `ddev-test/homebrew-ddev` and `ddev-test/homebrew-ddev-edge` so you can test Homebrew publishing.

1. Create a branch ending in `_release_trial` on `ddev-test/ddev`. Complete the [repository settings](#repository-settings-for-immutable-releases) in the `ddev-test` organization, and allow that branch in the `production-release` environment.
2. Prepare the version's image tags and push the release-prep commit to that branch. Wait for **Image build** to publish the tags to `ddevhq`, or to the namespace configured by `DOCKER_ORG`. Add release notes to an issue on `ddev-test/ddev`. Use a valid v1 prerelease tag so the test stays on the edge distribution channels.
3. Dispatch the signed build and release workflow on the test branch. Wait for the approval request, inspect the candidate and notes, and confirm the tag and release draft are absent.
4. Approve the publish job. The maintainer who dispatched the run may approve it. Check that the release is immutable, verify its signatures and attestations, and try the published artifacts. To start a test project, set `DDEV_DOCKER_ORG` to the trial image namespace, for example `DDEV_DOCKER_ORG=ddevhq ddev start`.
