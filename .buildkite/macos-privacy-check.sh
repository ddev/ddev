#!/usr/bin/env bash
# Fail when a macOS privacy (TCC) prompt is waiting for a click on this
# testbot's screen. Nobody can click it, so whatever asked, such as a Docker
# provider's VM asking for files on a network volume, waits until a test times
# out much later. sanetestbot.sh runs this after it has exercised the provider.
#
# Usage: macos-privacy-check.sh [window]
# The window, 30m by default, should cover this job's provider startup and
# testbot_maintenance.sh. Prompts that were answered are listed but pass.
#
# Full Disk Access never prompts: without it, access fails at once with
# "Operation not permitted". macos_brew_upgrade.sh reports apps whose upgrade
# lost that grant.

set -o errexit
set -o pipefail
set -o nounset

[ "$(uname -s)" = "Darwin" ] || exit 0

# shellcheck source=lib-diag.sh
source "$(dirname "$0")/lib-diag.sh"

window=${1:-30m}
rc=0
prompts=$(macos_privacy_prompt_list "${window}")
if [ -z "${prompts}" ]; then
  echo "No macOS privacy prompts in the last ${window}"
else
  echo "macOS privacy prompts on $(hostname) in the last ${window}:"
  echo "${prompts}" | awk -F'\t' '{ printf "  %s: %s asked for %s\n", $1, $2, $3 }'
  if grep -q '^waiting' <<<"${prompts}"; then
    echo "A prompt is waiting on the testbot's screen, and the job would hang on it."
    echo "Click Allow there, using Screen Sharing over Tailscale, or grant the app the"
    echo "permission in System Settings > Privacy & Security."
    rc=1
  fi
fi

# Local Network isn't a TCC permission, so it needs its own check. Other
# providers' jobs only report it, because they don't use Apple Container.
blocks=$(macos_local_network_blocks "${window}")
if [ "${blocks:-0}" -gt 0 ]; then
  echo "macOS blocked Apple Container's port forwarder ${blocks} time(s) in the last ${window},"
  echo "so its published ports reset. On the testbot's screen, allow container-runtime-linux,"
  echo "or turn it on in System Settings > Privacy & Security > Local Network."
  if [ "${DOCKER_TYPE:-}" = "socktainer" ]; then
    rc=1
  fi
fi

if [ "${rc}" != 0 ]; then
  echo "See \"macOS Privacy Prompts\" in docs/content/developers/buildkite-testmachine-setup.md."
fi
exit "${rc}"
