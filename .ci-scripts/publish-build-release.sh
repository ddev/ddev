#!/usr/bin/env bash
# Publishes the ddev-* artifacts of a workflow run as the assets of one release
# in a builds repository, such as ddev/ddev-pr-builds, for
# `ddev utility download-ddev` and scripts/install_ddev_head.sh.
#
# Each asset name carries the short commit SHA. checksums-<sha>.txt lists one
# commit's assets, and checksums.txt is a copy for the newest commit. The
# release keeps the builds of its KEEP_COMMITS newest commits, default 20, so
# `download-ddev --commit` can find recent ones. Clients read a checksums file
# first. Old assets go only after checksums.txt is replaced.
# The artifacts are copied as opaque files; nothing in them is extracted or run.
#
# Usage: publish-build-release.sh <source-repo> <run-id> <sha> <builds-repo> <tag> <notes>
# SOURCE_GH_TOKEN reads the run's artifacts and GH_TOKEN writes to the builds
# repository. Without them, gh uses its own login for both.

set -o errexit -o nounset -o pipefail

src=$1
run_id=$2
sha=$3
builds=$4
tag=$5
notes=$6
keep=${KEEP_COMMITS:-20}

[[ "${run_id}" =~ ^[0-9]+$ ]] || { echo "invalid run ID '${run_id}'" >&2; exit 1; }
[[ "${sha}" =~ ^[0-9a-f]{40}$ ]] || { echo "invalid commit SHA '${sha}'" >&2; exit 1; }
[[ "${tag}" =~ ^(main|pr-[0-9]+)$ ]] || { echo "invalid tag '${tag}'" >&2; exit 1; }
[[ "${keep}" =~ ^[1-9][0-9]*$ ]] || { echo "invalid KEEP_COMMITS '${keep}'" >&2; exit 1; }
short=${sha:0:7}

src_gh() {
  if [ -n "${SOURCE_GH_TOKEN:-}" ]; then
    GH_TOKEN="${SOURCE_GH_TOKEN}" gh "$@"
  else
    gh "$@"
  fi
}

work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT

# A build that finishes late is still published for --commit, but it must not
# replace a newer commit's build as the release's latest.
run_number=$(src_gh api "repos/${src}/actions/runs/${run_id}" --jq .run_number)
[[ "${run_number}" =~ ^[1-9][0-9]*$ ]] || { echo "invalid run number for ${run_id}" >&2; exit 1; }
newest=true
latest_sha=${sha}
if gh release view "${tag}" -R "${builds}" --json body --jq .body >"${work}/body" 2>/dev/null; then
  old=$(sed -n 's/^Commit: \([0-9a-f]\{40\}\).*$/\1/p' "${work}/body" | head -n 1)
  old_run_number=$(sed -n 's/^Run number: \([1-9][0-9]*\)$/\1/p' "${work}/body" | head -n 1)
  if [ -n "${old}" ] && [ -n "${old_run_number}" ]; then
    if [ "${run_number}" -lt "${old_run_number}" ]; then newest=false; fi
  elif [ -n "${old}" ] && [ "${old}" != "${sha}" ]; then
    # Older releases recorded the commit but omitted the run number.
    status=$(src_gh api "repos/${src}/compare/${old}...${sha}" --jq .status || echo unknown)
    if [ "${status}" = "behind" ]; then newest=false; fi
  fi
  if [ "${newest}" = "false" ]; then
    echo "${builds} ${tag} already has newer commit ${old}; publishing ${short} only for --commit"
    latest_sha=${old}
  fi
else
  latest=--latest=false
  if [ "${tag}" = "main" ]; then latest=--latest; fi
  gh release create "${tag}" -R "${builds}" --title "${tag}" --notes "${notes}" "${latest}"
fi

src_gh api "repos/${src}/actions/runs/${run_id}/artifacts?per_page=100" \
  --jq '.artifacts[] | select(.expired | not) | select(.name | test("^ddev-[a-z0-9-]+$")) | "\(.id) \(.name)"' >"${work}/artifacts"
if [ ! -s "${work}/artifacts" ]; then
  echo "run ${run_id} in ${src} has no ddev-* artifacts" >&2
  exit 1
fi

mkdir "${work}/assets"
while read -r id name; do
  echo "Downloading ${name} (artifact ${id})"
  src_gh api "repos/${src}/actions/artifacts/${id}/zip" >"${work}/assets/${name}-${short}.zip"
done <"${work}/artifacts"
(cd "${work}/assets" && sha256sum -- *.zip) >"${work}/checksums-${short}.txt"
cat "${work}/checksums-${short}.txt"

gh release upload "${tag}" -R "${builds}" --clobber "${work}"/assets/*.zip
gh release upload "${tag}" -R "${builds}" --clobber "${work}/checksums-${short}.txt"
if [ "${newest}" = "true" ]; then
  cp "${work}/checksums-${short}.txt" "${work}/checksums.txt"
  gh release upload "${tag}" -R "${builds}" --clobber "${work}/checksums.txt"
  gh release edit "${tag}" -R "${builds}" --notes "${notes}

Commit: ${sha}
Run: https://github.com/${src}/actions/runs/${run_id}
Run number: ${run_number}"
fi

# Keep the newest commits' builds, by upload time, and always the latest one.
gh api "repos/${builds}/releases/tags/${tag}" >"${work}/release.json"
jq -r --argjson keep "${keep}" --arg latest "${latest_sha:0:7}" '
  [.assets[] | select(.name | test("^checksums-[0-9a-f]{7}\\.txt$"))]
  | sort_by(.created_at) | reverse | .[:$keep]
  | map(.name | capture("^checksums-(?<s>[0-9a-f]{7})").s) + [$latest]
  | unique | .[]' "${work}/release.json" >"${work}/keep.txt"
jq -r '.assets[] | select(.name | test("-[0-9a-f]{7}\\.(zip|txt)$")) | "\(.id) \(.name)"' "${work}/release.json" >"${work}/assets.txt"
while read -r id name; do
  asset_sha=$(sed -E 's/^.*-([0-9a-f]{7})\.(zip|txt)$/\1/' <<<"${name}")
  if ! grep -qx "${asset_sha}" "${work}/keep.txt"; then
    echo "Deleting old asset ${name}"
    gh api -X DELETE "repos/${builds}/releases/assets/${id}"
  fi
done <"${work}/assets.txt"

if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "latest_sha=${latest_sha:0:7}" >>"${GITHUB_OUTPUT}"
fi

echo "Published ${short} to https://github.com/${builds}/releases/tag/${tag}"
