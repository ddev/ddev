#!/usr/bin/env bash
# Upgrade Homebrew packages on a macOS testbot, and report what the upgrade
# changed and which apps lost their macOS privacy grants with it.
#
# Testbots upgrade on purpose, so that a new release of a dependency such as
# Kiri breaks a build when it breaks DDEV. An upgrade can also leave a prompt
# on the testbot's screen that nobody can click, or silently drop a Full Disk
# Access grant, and the test then fails long after the cause. So this script:
#
#   1. Lists the packages the upgrade changed, in the log, and as a Buildkite
#      annotation when it runs in a job.
#   2. Compares the code identity of each cask app, each cask binary, and each
#      Homebrew program that a LaunchAgent starts with the one it saw last
#      time. macOS keys a grant to that identity: an app bundle by bundle ID
#      and signing requirement, anything else by its path as well, and an
#      ad-hoc signed binary by its hash. A changed identity means the grants
#      have to be given again. The comparison is against the last run, not
#      only this upgrade, so it also catches apps that update themselves,
#      such as Kiri.
#   3. Removes the quarantine from cask apps, so their next launch doesn't
#      wait on a Gatekeeper "Open" dialog.
#
# testbot_maintenance.sh runs it on every macOS job. A runner without
# Buildkite, such as the Claude Code runner, runs it from a LaunchAgent; see
# "macOS Privacy Prompts" in docs/content/developers/buildkite-testmachine-setup.md.
#
# Environment:
#   BREW_UPGRADE_SKIP_CASKS  Casks to leave alone this time, space-separated,
#                            for example a program that is busy.
#   DDEV_TESTBOT_STATE_DIR   Where the state lives, by default
#                            ~/.local/state/ddev-testbot.
#
# State:
#   identities.tsv           The identities seen last time.
#   identity-changes.log     Changes nobody has dealt with yet. Icinga warns
#                            while it isn't empty. Delete it after granting
#                            the permissions again.

set -o errexit
set -o pipefail
set -o nounset

[ "$(uname -s)" = "Darwin" ] || exit 0

STATE_DIR=${DDEV_TESTBOT_STATE_DIR:-${HOME}/.local/state/ddev-testbot}
IDENTITIES=${STATE_DIR}/identities.tsv
CHANGES_LOG=${STATE_DIR}/identity-changes.log
BREW_PREFIX=$(brew --prefix)
mkdir -p "${STATE_DIR}"

# Apps that aren't always installed as casks, but that testbots run.
EXTRA_APPS=("/Applications/OrbStack.app" "/Applications/Rancher Desktop.app" "/Applications/Docker.app")

# cask_artifacts prints "<cask>\t<kind>\t<path>" for each app and binary an
# installed cask put on the machine.
function cask_artifacts {
  brew info --json=v2 --installed --cask 2>/dev/null | jq -r --arg prefix "${BREW_PREFIX}" '
    .casks[] | .token as $t | .artifacts[]? |
    if has("app") then
      ((.app[1].target? // .app[0]) as $p |
        "\($t)\tapp\t" + (if ($p | startswith("/")) then $p else "/Applications/" + ($p | split("/") | last) end))
    elif has("binary") then
      ((.target? // .binary[1].target? // (.binary[0] | split("/") | last)) as $p |
        "\($t)\tbinary\t" + (if ($p | startswith("/")) then $p else $prefix + "/bin/" + $p end))
    else empty end' || true
}

# launchagent_programs prints "launchagent:<label>\tbinary\t<path>" for each
# LaunchAgent whose program is a Homebrew binary. Such a program is the
# "responsible process" for everything it starts, so its grants are the ones
# that count, and Homebrew moves it to a new path on every upgrade.
function launchagent_programs {
  local plist label prog
  for plist in "${HOME}"/Library/LaunchAgents/*.plist; do
    [ -f "${plist}" ] || continue
    label=$(plutil -extract Label raw "${plist}" 2>/dev/null) || continue
    prog=$(plutil -extract Program raw "${plist}" 2>/dev/null ||
      plutil -extract ProgramArguments.0 raw "${plist}" 2>/dev/null) || continue
    prog=$(realpath "${prog}" 2>/dev/null) || continue
    case "${prog}" in
      "${BREW_PREFIX}"/*) printf 'launchagent:%s\tbinary\t%s\n' "${label}" "${prog}" ;;
    esac
  done
}

# designated_requirement prints a program's signing requirement, which a TCC
# grant records, or "unsigned".
function designated_requirement {
  local dr
  dr=$(codesign -dr - "$1" 2>/dev/null | sed -nE 's/^(# )?designated => //p' | head -1)
  echo "${dr:-unsigned}"
}

# code_identities prints "<key>\t<kind>\t<real path>\t<requirement>", sorted.
function code_identities {
  local key kind path real app
  {
    cask_artifacts
    launchagent_programs
    for app in "${EXTRA_APPS[@]}"; do
      printf 'app:%s\tapp\t%s\n' "$(basename "${app}" .app)" "${app}"
    done
  } | awk -F'\t' '!seen[$3]++' | while IFS=$'\t' read -r key kind path; do
    [ -e "${path}" ] || continue
    real=$(realpath "${path}" 2>/dev/null || echo "${path}")
    printf '%s\t%s\t%s\t%s\n' "${key}" "${kind}" "${real}" "$(designated_requirement "${real}")"
  done | sort -u -t $'\t' -k1,1
}

# identity_changes <old> <new> prints a line for each program whose grants a
# change of identity dropped.
function identity_changes {
  awk -F'\t' '
    NR == FNR { path[$1] = $3; req[$1] = $4; next }
    !($1 in path) { next }
    {
      why = ""
      if (req[$1] != $4) {
        why = ($4 ~ /^cdhash/) ? "its ad-hoc signature changed" : "its signing requirement changed"
      } else if ($2 != "app" && path[$1] != $3) {
        why = "it moved from " path[$1]
      }
      if (why != "") printf "%s (%s): %s\n", $1, $3, why
    }' "$1" "$2"
}

# package_versions prints "<name> <versions>" for every formula and cask.
function package_versions {
  { brew list --formula --versions; brew list --cask --versions; } 2>/dev/null | sort
}

# version_changes <before> <after> prints "name old -> new" for each package
# the upgrade changed.
function version_changes {
  awk '
    NR == FNR { n = $1; $1 = ""; old[n] = substr($0, 2); next }
    { n = $1; $1 = ""; v = substr($0, 2)
      if (!(n in old)) printf "%s: new, %s\n", n, v
      else if (old[n] != v) printf "%s: %s -> %s\n", n, old[n], v }' "$1" "$2"
}

# annotate <style> <markdown> adds a Buildkite annotation when this runs in
# a job.
function annotate {
  if [ -n "${BUILDKITE_JOB_ID:-}" ] && command -v buildkite-agent >/dev/null 2>&1; then
    printf '%s\n' "$2" | buildkite-agent annotate --style "$1" \
      --context "brew-upgrade-${BUILDKITE_JOB_ID}" || true
  fi
}

work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT

package_versions >"${work}/before"

# buildkite-agent@4 runs this job; an upgrade under it would also drop its
# grants, which "Remove the buildkite-agent Prompts" in the setup docs avoids.
if brew list --formula buildkite-agent@4 >/dev/null 2>&1; then
  brew pin buildkite-agent@4
fi

upgrade_rc=0
if [ -n "${BREW_UPGRADE_SKIP_CASKS:-}" ]; then
  brew upgrade --formula -y || upgrade_rc=$?
  casks=$(brew outdated --cask --quiet 2>/dev/null |
    grep -vxF -f <(tr -s ' ' '\n' <<<"${BREW_UPGRADE_SKIP_CASKS}") || true)
  if [ -n "${casks}" ]; then
    # shellcheck disable=SC2086
    brew upgrade --cask -y ${casks} || upgrade_rc=$?
  fi
else
  brew upgrade -y || upgrade_rc=$?
fi

package_versions >"${work}/after"
upgraded=$(version_changes "${work}/before" "${work}/after")

# An upgraded cask app is quarantined again, so its next launch waits on a
# Gatekeeper "Open" dialog that nobody on a testbot can click.
{
  cask_artifacts | awk -F'\t' '$2 == "app" { print $3 }'
  printf '%s\n' "${EXTRA_APPS[@]}"
} | sort -u | while IFS= read -r app; do
  if [ -d "${app}" ] && grep -q com.apple.quarantine < <(xattr -r "${app}" 2>/dev/null); then
    echo "Removing the quarantine from ${app}"
    xattr -dr com.apple.quarantine "${app}" || true
  fi
done

code_identities >"${work}/identities"
changes=""
if [ -f "${IDENTITIES}" ]; then
  changes=$(identity_changes "${IDENTITIES}" "${work}/identities")
fi
cp "${work}/identities" "${IDENTITIES}"

if [ -n "${upgraded}" ]; then
  echo "Homebrew upgraded on $(hostname -s):"
  echo "${upgraded}"
fi

# The annotations are Markdown, whose backticks are meant literally.
# shellcheck disable=SC2016
if [ -n "${changes}" ]; then
  {
    echo "$(date '+%Y-%m-%d %H:%M:%S') on $(hostname -s):"
    echo "${changes}"
  } >>"${CHANGES_LOG}"
  echo "+++ macOS privacy grants lost on $(hostname -s)"
  echo "${changes}"
  echo "macOS no longer applies the earlier Full Disk Access, Local Network, or"
  echo "other privacy grants to these programs. Grant them again on the testbot's"
  echo "screen, in System Settings > Privacy & Security, then delete"
  echo "${CHANGES_LOG}."
  annotate warning "$(printf '**%s: Homebrew upgrade dropped macOS privacy grants**\n\n```\n%s\n```\n\nUpgraded:\n\n```\n%s\n```\n\nA test that hangs on this testbot may be waiting on a permission prompt. Grant the permissions again, then delete `%s`.' \
    "$(hostname -s)" "${changes}" "${upgraded:-nothing}" "${CHANGES_LOG}")"
elif [ -n "${upgraded}" ]; then
  annotate info "$(printf '**%s: Homebrew upgraded**\n\n```\n%s\n```\n\nIf this build fails where others pass, check these first.' \
    "$(hostname -s)" "${upgraded}")"
fi

exit "${upgrade_rc}"
