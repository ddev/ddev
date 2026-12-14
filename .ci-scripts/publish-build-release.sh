#!/usr/bin/env bash
# Publishes the ddev-* artifacts of a workflow run as the assets of one release
# in a builds repository, such as ddev/ddev-pr-builds, for
# `ddev utility download-ddev` and scripts/install_ddev_head.sh.
# Each asset name carries the short commit SHA, and checksums.txt lists the
# current set. Clients read checksums.txt first, and the old assets go only
# after it is replaced, so a client never sees a half-replaced build.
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

[[ "${run_id}" =~ ^[0-9]+$ ]] || { echo "invalid run ID '${run_id}'" >&2; exit 1; }
[[ "${sha}" =~ ^[0-9a-f]{40}$ ]] || { echo "invalid commit SHA '${sha}'" >&2; exit 1; }
[[ "${tag}" =~ ^(main|pr-[0-9]+)$ ]] || { echo "invalid tag '${tag}'" >&2; exit 1; }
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

# A build that finishes late must not replace a newer commit's build.
if gh release view "${tag}" -R "${builds}" --json body --jq .body >"${work}/body" 2>/dev/null; then
  old=$(sed -n 's/^Commit: \([0-9a-f]\{40\}\).*$/\1/p' "${work}/body" | head -n 1)
  if [ -n "${old}" ] && [ "${old}" != "${sha}" ]; then
    status=$(src_gh api "repos/${src}/compare/${old}...${sha}" --jq .status || echo unknown)
    if [ "${status}" = "behind" ]; then
      echo "${builds} ${tag} already has newer commit ${old}; not publishing ${sha}"
      exit 0
    fi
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
(cd "${work}/assets" && sha256sum -- *.zip) >"${work}/checksums.txt"
cat "${work}/checksums.txt"

gh release upload "${tag}" -R "${builds}" --clobber "${work}"/assets/*.zip
gh release upload "${tag}" -R "${builds}" --clobber "${work}/checksums.txt"
gh release edit "${tag}" -R "${builds}" --notes "${notes}

Commit: ${sha}
Run: https://github.com/${src}/actions/runs/${run_id}"

gh api "repos/${builds}/releases/tags/${tag}" --jq '.assets[] | "\(.id) \(.name)"' >"${work}/assets.txt"
while read -r id name; do
  if [ "${name}" != "checksums.txt" ] && [ ! -f "${work}/assets/${name}" ]; then
    echo "Deleting old asset ${name}"
    gh api -X DELETE "repos/${builds}/releases/assets/${id}"
  fi
done <"${work}/assets.txt"

echo "Published ${short} to https://github.com/${builds}/releases/tag/${tag}"
