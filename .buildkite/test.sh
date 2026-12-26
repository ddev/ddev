#!/usr/bin/env bash
# This script is used to build ddev/ddev using buildkite

set -eu -o pipefail

# Disable git pager
export GIT_PAGER=""

# We can skip builds with commit message of [skip buildkite] or [skip ci].
# A build started by hand, from the Buildkite UI or API (`bk build create`),
# runs anyway, as the step `if:` in each pipeline yml allows.
DDEV_COMMIT_MESSAGE=$(git log -1 --pretty=%s 2>/dev/null || echo "")
if [[ ${BUILDKITE_SOURCE:-} != "ui" && ${BUILDKITE_SOURCE:-} != "api" ]] && { [[ ${BUILDKITE_MESSAGE:-} == *"[skip buildkite]"* ]] || [[ ${BUILDKITE_MESSAGE:-} == *"[skip ci]"* ]] || [[ ${DDEV_COMMIT_MESSAGE} == *"[skip buildkite]"* ]] || [[ ${DDEV_COMMIT_MESSAGE} == *"[skip ci]"* ]]; }; then
  echo "+++ SKIP: Build skipped due to commit message"
  echo "BUILDKITE_MESSAGE=${BUILDKITE_MESSAGE:-}"
  echo "DDEV_COMMIT_MESSAGE=${DDEV_COMMIT_MESSAGE}"
  exit 0
fi

# shellcheck source=lib-only.sh
source "$(dirname "$0")/lib-only.sh"
skip_unless_named_by_only

# The phase test.sh is in, for the failure report when it exits early.
CURRENT_PHASE="fetching public variables"
public_variables=$("$(dirname "$0")/../.ci-scripts/load-public-variables.sh")
echo "${public_variables}"
while IFS= read -r line; do
  if [[ -n "${line}" ]]; then export "${line?}"; fi
done <<< "${public_variables}"

# A changed image may still be waiting on image-push.yml's approval
CURRENT_PHASE="waiting for images"
"$(dirname "$0")/../containers/wait-for-images.sh"

# Linux testbots, including WSL2, keep Homebrew here. On macOS, /home is an
# autofs mount that TCC treats as a network volume, so looking up a command
# there makes macOS ask buildkite-agent for network volume access, which
# hangs the job until someone clicks Allow.
if [ "$(uname -s)" = "Linux" ]; then
  export PATH=$PATH:/home/linuxbrew/.linuxbrew/bin
fi
os=$(go env GOOS)

# GOTEST_SHORT=22 means drupal12
export GOTEST_SHORT=22
if [ ${OSTYPE:-unknown}  = "msys" ]; then export GOTEST_SHORT=true; fi

export DDEV_SKIP_NODEJS_TEST=true

export DOCKER_SCAN_SUGGEST=false
export DOCKER_SCOUT_SUGGEST=false

# Provider bring-up/cleanup logic (TIMEOUT detection, provider_bringup,
# provider_shutdown) is shared with perf.sh -- see lib-provider.sh.
# shellcheck source=lib-provider.sh
source "$(dirname "$0")/lib-provider.sh"

# report_startup_exit names the phase that failed when test.sh exits before
# the tests start, so the end of the log doesn't show only an exit status.
function report_startup_exit {
  local rc=$1
  if [ "${rc}" != 0 ] && [ -n "${CURRENT_PHASE}" ]; then
    echo "+++ FAILED: test.sh exited with status ${rc} before the tests started, during: ${CURRENT_PHASE}"
    if [ "${rc}" = 143 ]; then
      echo "Status 143 means the job was canceled or killed."
    fi
  fi
}
trap 'report_startup_exit $?' EXIT

# post_test_maintenance cleans up after the tests. A failure there doesn't fail
# this job, but it can break the next one on this testbot, so annotate the build.
function post_test_maintenance {
  local rc=0 problem=""
  echo "--- running testbot_maintenance.sh (post-test)"
  ${TIMEOUT} 10m bash "$(dirname "$0")/testbot_maintenance.sh" || rc=$?
  if [ "${rc}" != 0 ]; then
    problem="post-test testbot_maintenance.sh $(describe_rc "${rc}" 10m)"
  elif ! ${TIMEOUT} 20s docker buildx version; then
    problem="docker buildx doesn't work after post-test maintenance"
  fi
  [ -n "${problem}" ] || return 0
  echo "+++ WARNING: ${problem}"
  if command -v buildkite-agent >/dev/null 2>&1; then
    printf '**%s: %s**\n\nLater jobs on this testbot may fail. See the end of the job log.\n' "$(hostname -s)" "${problem}" |
      buildkite-agent annotate --style warning --context "post-test-maintenance-${BUILDKITE_JOB_ID:-}" || true
  fi
}

# On macOS, we can have several different docker providers, allow testing all.
# They stay running between jobs; provider_bringup picks this job's provider
# with DOCKER_CONTEXT (see lib-provider.sh).
if [ "${os:-}" = "darwin" ]; then
  function cleanup {
    report_startup_exit $?
    # Post-test maintenance, while the provider is still up.
    if [ "${RAN_TESTS:-false}" = "true" ]; then
      post_test_maintenance
    fi
    if [ "${PROVIDER_EXCLUSIVE}" = "true" ]; then
      provider_shutdown
    else
      restore_resting_provider
    fi
  }
  trap cleanup EXIT
  # A canceled job has only the agent's grace period left, so skip the slow
  # maintenance.
  trap 'RAN_TESTS=false; exit 143' TERM INT

  if [ "${PROVIDER_EXCLUSIVE}" = "true" ]; then
    # Start with a predictable docker provider running
    cleanup
  fi

  echo "initial docker context situation:"
  docker context ls
fi

CURRENT_PHASE="bringing up docker provider ${DOCKER_TYPE:-notset}"
provider_bringup

echo
echo "buildkite building ${BUILDKITE_JOB_ID:-} at $(date) on $(hostname) as USER=${USER:-unknown} for OS=${os:-} DOCKER_TYPE=${DOCKER_TYPE:-notset} in ${PWD} with GOTEST_SHORT=${GOTEST_SHORT:-notset} golang=$(go version | awk '{print $3}')"

echo
case ${DOCKER_TYPE:-none} in
  "docker-ce")
    echo "Running docker-ce (Docker CE)"
    ;;
  "docker-desktop")
    echo "docker-desktop for mac version=$(scripts/docker-desktop-version.sh)"
    ;;
  "colima")
    echo "colima version=$(colima version)"
    ;;
  "colima_vz")
    echo "colima version=$(colima version)"
    ;;
  "lima")
    echo "limactl --version=$(limactl --version)"
    ;;
  "orbstack")
    echo "orbstack version=$(orbctl version)"
    ;;
  "rancher-desktop")
    echo "rancher-desktop=$(~/.rd/bin/rdctl version)"
    ;;
  "podman-rootless")
    echo "podman version=$(podman --version)"
    ;;
  "socktainer")
    echo "socktainer version=$(socktainer --version) $(container --version)"
    ;;
  "kiri")
    # Kiri updates itself, so the version can change between jobs.
    echo "kiri version=$(kiri --version)"
    ;;
  "wsl2dockerinside")
    echo "Running wsl2dockerinside"
    ;;
  "dockerforwindows")
    echo "Running Windows docker desktop for windows"
    ;;
  "wsl2-docker-desktop")
    echo "Running wsl2-docker-desktop"
    ;;
  *)
    echo "$DOCKER_TYPE not found"
    ;;
esac

echo "Docker version:"
run_phase "docker version" 60s docker version
echo

export DDEV_NONINTERACTIVE=true
export DDEV_DEBUG=true

# If this is a PR and the diff doesn't have code, skip it
CURRENT_PHASE="checking for relevant changes"
set -x
if [ "${BUILDKITE_PULL_REQUEST:-false}" != "false" ]; then
  # Find the merge base between the PR branch and the base branch
  MERGE_BASE=$(git merge-base HEAD refs/remotes/origin/${BUILDKITE_PULL_REQUEST_BASE_BRANCH:-})
  # Check if there are any changes in the specified directories or files since the merge base
  if ! git diff --name-only "$MERGE_BASE" | grep -E '^(\.buildkite/|Makefile$|pkg/|cmd/|vendor/|winpkg/|go\.)' >/dev/null; then
    echo "+++ SKIP: No relevant code changes found"
    echo "No changes in: .buildkite/, Makefile, pkg/, cmd/, vendor/, winpkg/, go.*"
    exit 0
  fi

fi
set +x

# Every ddev this job runs, including testbot_maintenance.sh's cleanup and the
# final poweroff, is HEAD. A testbot's installed ddev can be missing (the
# installer tests uninstall it) or stale, which leaves containers running.
echo "--- Building ddev"
CURRENT_PHASE="building ddev"
make build
export PATH="$PWD/.gotmp/bin/$(go env GOOS)_$(go env GOARCH):$PATH"
ddev version

# Run any testbot maintenance that may need to be done
echo "--- running testbot_maintenance.sh"
run_phase "testbot_maintenance.sh" 10m bash "$(dirname "$0")/testbot_maintenance.sh"

# Our testbot should be sane, run the testbot checker to make sure.
# sanetestbot.sh bounds each of its steps; this limit is only a backstop.
echo "--- running sanetestbot.sh"
run_phase "sanetestbot.sh" 10m bash "$(dirname "$0")/sanetestbot.sh"
CURRENT_PHASE="final setup"

# Rootless podman and Apple Container cannot bind privileged ports (<1024), so
# the DDEV router must use non-privileged ports. This must run AFTER testbot_maintenance.sh, which
# deletes ~/.ddev/global_config.yaml; otherwise the override is wiped and the
# config regenerates with the default 80/443 (which rootless podman can't bind).
if [ "${DOCKER_TYPE:-}" = "podman-rootless" ] || [ "${DOCKER_TYPE:-}" = "socktainer" ]; then
  ddev config global --router-http-port=8080 --router-https-port=8443
fi

# Close the setup sections before starting tests
echo "~~~ Setup complete, starting tests"

# Make sure we start with mutagen daemon off.
unset MUTAGEN_DATA_DIRECTORY
if [ -f ~/.ddev/bin/mutagen -o -f ~/.ddev/bin/mutagen.exe ]; then
  MUTAGEN_DATA_DIRECTORY=~/.mutagen ~/.ddev/bin/mutagen daemon stop || true
  # Branches from before v1.26.0 still use ~/.ddev_mutagen_data_directory
  for dir in ~/.ddev/.mutagen_data ~/.ddev_mutagen_data_directory; do
    [ -d "${dir}" ] || continue
    MUTAGEN_DATA_DIRECTORY="${dir}" ~/.ddev/bin/mutagen sync terminate -a || true
    MUTAGEN_DATA_DIRECTORY="${dir}" ~/.ddev/bin/mutagen daemon stop || true
  done
fi
if command -v killall >/dev/null ; then
  killall mutagen || true
fi

echo "--- Running tests..."

# Note: Windows installer tests are no longer run here. They run in their own
# dedicated Buildkite pipeline (.buildkite/installer-test.sh +
# .buildkite/windows-installer.yml), decoupled from this suite so they can fan
# out across runners.

# From here on, cleanup (the EXIT trap) runs testbot_maintenance.sh post-test.
RAN_TESTS=true
CURRENT_PHASE=""
# set -e would abort here on a test failure before RV is captured, skipping
# the artifact upload below -- wrapping in `if` suppresses that so a failing
# run still uploads its results (matches GHA's if: always() upload step).
if make ${MAKE_TARGET:-test} TESTARGS="${TESTARGS:-}" TESTPKG="${TESTPKG:-}" TESTFILE="${TESTFILE:-}" | sed -u 's/^--- FAIL:/+++ FAIL:/; /\//!s/^=== RUN /--- RUN /'; then
  RV=0
else
  RV=$?
fi
echo "test.sh completed with status=$RV"

# Per-test JSON gotestsum wrote under GOTESTSUM_JSONFILE_DIR (Makefile) --
# uploaded as a build artifact for the CI test-runtime collector (see
# perf/collector/README.md). No-op if unset/empty.
if [ -n "${GOTESTSUM_JSONFILE_DIR:-}" ] && [ -d "${GOTESTSUM_JSONFILE_DIR}" ]; then
  buildkite-agent artifact upload "${GOTESTSUM_JSONFILE_DIR}/*.ndjson"
fi
# socktainer logs its DNS registrations and forwarder restarts, which explain
# container name and internet lookup failures. The next job overwrites it.
if [ "${DOCKER_TYPE:-}" = "socktainer" ] && [ -f ~/tmp/socktainer.log ]; then
  (cd ~/tmp && buildkite-agent artifact upload socktainer.log) || true
fi
# Kiri's own logs, for a failure that comes from the engine or its VM.
if [ "${DOCKER_TYPE:-}" = "kiri" ] && [ -d ~/.kiri/logs ]; then
  (cd ~/.kiri && buildkite-agent artifact upload "logs/*") || true
fi

ddev poweroff || true

exit $RV
