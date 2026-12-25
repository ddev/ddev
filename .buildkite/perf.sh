#!/usr/bin/env bash
# Nightly performance-benchmark entry point for Buildkite, run in place of
# test.sh by the perf-*.yml pipelines (see perf/README.md for why these are
# separate, schedule-triggered Buildkite pipelines rather than steps added to
# the existing push/PR-triggered test pipelines). Shares Docker-provider
# bring-up/cleanup logic with test.sh via lib-provider.sh so the two can't
# drift out of sync.
set -eu -o pipefail

export GIT_PAGER=""

export DDEV_NONINTERACTIVE=true
# Seven-plus legs run this nightly; without this they'd report as real user
# activity in analytics.
export DDEV_NO_INSTRUMENTATION=true

# A build started by hand, from the Buildkite UI or API, runs anyway.
if [[ ${BUILDKITE_SOURCE:-} != "ui" && ${BUILDKITE_SOURCE:-} != "api" ]] && { [[ ${BUILDKITE_MESSAGE:-} == *"[skip buildkite]"* ]] || [[ ${BUILDKITE_MESSAGE:-} == *"[skip ci]"* ]]; }; then
  echo "+++ SKIP: Build skipped due to commit message"
  exit 0
fi

# A changed image may still be waiting on image-push.yml's approval
"$(dirname "$0")/../containers/wait-for-images.sh"

os=$(go env GOOS)

# Stop the other providers so idle VMs don't skew the measurements.
export PROVIDER_EXCLUSIVE=true
# shellcheck source=lib-provider.sh
source "$(dirname "$0")/lib-provider.sh"

if [ "${os:-}" = "darwin" ]; then
  function cleanup {
    provider_shutdown
  }
  trap cleanup EXIT

  # Start with a predictable docker provider running
  cleanup
fi

provider_bringup

# Rootless podman and Apple Container cannot bind privileged ports (<1024), so
# the DDEV router must use non-privileged ports -- same overrides test.sh
# applies for these DOCKER_TYPEs.
if [ "${DOCKER_TYPE:-}" = "podman-rootless" ] || [ "${DOCKER_TYPE:-}" = "socktainer" ]; then
  ddev config global --router-http-port=8080 --router-https-port=8443
fi

# Without this, a provider that doesn't forward published ports fails the
# leg only at the Drupal install, as a bare connection reset.
echo "--- Checking that a published port answers from the host"
bash "$(dirname "$0")/published-port-check.sh"

echo
echo "buildkite perf run ${BUILDKITE_JOB_ID:-} at $(date) on $(hostname) as USER=${USER:-unknown} for OS=${os:-} DOCKER_TYPE=${DOCKER_TYPE:-notset}"
echo

echo "--- Building ddev"
make build
export PATH="$PWD/.gotmp/bin/$(go env GOOS)_$(go env GOARCH):$PATH"
ddev version

# A ddev without Apple Container support fails to start a project on
# socktainer, so skip the leg until the built ddev recognizes the provider.
if [ "${DOCKER_TYPE:-}" = "socktainer" ]; then
  docker_platform=$(ddev version -j | jq -r '.raw["docker-platform"]')
  if [ "${docker_platform}" != "apple-container" ]; then
    echo "+++ SKIP: this ddev does not support socktainer (docker-platform=${docker_platform}), see https://github.com/ddev/ddev/issues/7372"
    exit 0
  fi
fi

# Kiri older than 0.3.0 can't start a DDEV project, and a ddev without Kiri
# detection reports a generic platform, so skip the leg until both are in place.
if [ "${DOCKER_TYPE:-}" = "kiri" ]; then
  docker_platform=$(ddev version -j | jq -r '.raw["docker-platform"]')
  if [ "${docker_platform}" != "kiri" ]; then
    echo "+++ SKIP: this ddev does not recognize Kiri (docker-platform=${docker_platform})"
    exit 0
  fi
fi

echo "--- Provisioning benchmark project"
# Reused across nightly runs rather than recreated every time: re-running
# `composer create-project` nightly would add Composer/network variance
# unrelated to what we're actually trying to measure. Each metric script
# resets the db/files/opcache it needs before timing itself (see
# perf/lib/reset-drupal.sh), so reusing the codebase is safe.
# PERF_PROJECT_DIR_SUFFIX (not a full path override) lets a leg get its own
# isolated project dir without baking a `~`/$HOME-relative path into YAML,
# where it wouldn't actually expand (env: values are literal strings, not
# passed through the shell) -- appending here, where $HOME is real, does.
PERF_PROJECT_DIR="${PERF_PROJECT_DIR:-$HOME/tmp/ddev-perf-drupal11${PERF_PROJECT_DIR_SUFFIX:-}}"

# A container that exits at once otherwise leaves only "service web has
# exited", with nothing about why, and the cleanup trap removes it.
function report_start_failure {
  local name
  name=$(basename "$PERF_PROJECT_DIR")
  echo "+++ FAILED: ddev start of ${name}"
  diag_cmd 30s docker logs --tail 100 "ddev-${name}-web"
  diag_cmd 30s docker logs --tail 100 "ddev-${name}-db"
  docker_diagnostics
  exit 1
}

# `ddev config` writes the current default nodejs_version into config.yaml.
# This project outlives the runs, so when the default changes, the pinned
# version makes every no-cache rebuild install Node.js with n (#9321).
function unpin_nodejs_version {
  sed -i.bak '/^nodejs_version:/d' .ddev/config.yaml
  rm -f .ddev/config.yaml.bak
}

if [ ! -d "$PERF_PROJECT_DIR/web/core" ]; then
  echo "No existing Drupal11 codebase found at $PERF_PROJECT_DIR; provisioning it once."
  mkdir -p "$PERF_PROJECT_DIR"
  (
    cd "$PERF_PROJECT_DIR"
    # Project name is derived from the directory, not a fixed literal: a leg that
    # sets PERF_PROJECT_DIR to get its own isolated project (e.g. a Mutagen-off
    # variant, see perf-macos-shared-providers.yml) needs its own ddev project
    # name too, or its registration collides with the default project's.
    ddev config --project-type=drupal11 --docroot=web --project-name="$(basename "$PERF_PROJECT_DIR")" \
      ${PERF_PERFORMANCE_MODE:+--performance-mode="$PERF_PERFORMANCE_MODE"}
    unpin_nodejs_version
    ddev start -y || report_start_failure
    ddev composer create-project "drupal/recommended-project:^11"
  )
else
  echo "Reusing existing Drupal11 codebase at $PERF_PROJECT_DIR"
  (
    cd "$PERF_PROJECT_DIR"
    # Re-assert the performance mode on every run, not just at first provision:
    # it lives in the project's own .ddev/config.yaml, which outlives the run, so
    # a leg whose PERF_PERFORMANCE_MODE changed (or whose project predates it)
    # would otherwise keep benchmarking under the old mode indefinitely.
    if [ -n "${PERF_PERFORMANCE_MODE:-}" ]; then
      ddev config --performance-mode="$PERF_PERFORMANCE_MODE"
    fi
    unpin_nodejs_version
    ddev start -y || report_start_failure
  )
fi

# drupal/recommended-project doesn't include drush/drush, which 05-drush-install.sh
# needs -- add it once if missing, whether this is a fresh provision or a project
# from before this check existed.
if ! ( cd "$PERF_PROJECT_DIR" && ddev drush --version >/dev/null 2>&1 ); then
  echo "drush not available in $PERF_PROJECT_DIR; adding it once."
  ( cd "$PERF_PROJECT_DIR" && ddev composer require "drush/drush:^13" )
fi

PROJECT_URL=$(cd "$PERF_PROJECT_DIR" && ddev describe -j | jq -r '.raw.primary_url')

echo "~~~ Setup complete, starting benchmark battery"
export DDEV_PERF_PROJECT_DIR="$PERF_PROJECT_DIR"
export DDEV_PERF_SITE_URL="$PROJECT_URL"
# Named per DOCKER_PROVIDER_LABEL/DOCKER_TYPE, not a fixed "perf-result.json":
# perf-macos-shared-providers.yml runs several providers as separate jobs within
# ONE build, and Buildkite artifacts are only unique per job, not per build -- a
# fixed name would make several same-named artifacts indistinguishable in the
# Buildkite UI. DOCKER_PROVIDER_LABEL (when set) takes priority over DOCKER_TYPE
# so two legs sharing a DOCKER_TYPE for provider bring-up (e.g. two orbstack
# variants) still upload distinctly-named artifacts. collect.js collects every
# perf-result*.json artifact from a build, so this doesn't need to match
# anything on that end.
RESULT_FILE="perf-result-${DOCKER_PROVIDER_LABEL:-${DOCKER_TYPE:-unknown}}.json"
# run-benchmark.sh's contract is "one JSON result line on stdout" (see its own
# header comment), and everything else it prints is explicitly redirected to
# stderr for exactly this reason -- but that contract has already been broken
# once by a step that forgot to redirect (npm ci's own output). Rather than
# trust every current and future step in that chain to honor the contract,
# capture the full output for the Buildkite log (tee, as before) but only
# take the LAST line for the artifact: the JSON echo is always the final
# stdout write, so this is safe regardless of what anything upstream prints.
RAW_OUTPUT="$(mktemp)"
"$(dirname "$0")/../perf/run-benchmark.sh" | tee "$RAW_OUTPUT"
tail -n1 "$RAW_OUTPUT" > "$RESULT_FILE"

echo "--- Validating result JSON"
if ! jq -e . "$RESULT_FILE" >/dev/null 2>&1; then
  echo "FATAL: $RESULT_FILE is not valid JSON -- failing here instead of" >&2
  echo "uploading something collect.js can't parse. Full run-benchmark.sh output:" >&2
  cat "$RAW_OUTPUT" >&2
  exit 1
fi

echo "--- Uploading result artifact"
buildkite-agent artifact upload "$RESULT_FILE"
