#!/usr/bin/env bash
# check-fork-approval.sh
#
# Decides whether image-push.yml may publish what a fork's "Image build" run
# produced. Exits 0 if the fork's owner and whoever started the run can both
# push here, or if a reviewer approved that run and it left .github/ alone.
#
# Env:
#   GH_TOKEN, GITHUB_REPOSITORY
#   RUN_ID      - the "Image build" run
#   RUN_ACTOR   - who started it
#   HEAD_OWNER  - owner of the fork it was built from
#   HEAD_SHA    - commit it was built from
#   BASE_BRANCH - branch to compare HEAD_SHA with

set -eu -o pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
: "${GITHUB_REPOSITORY:?}" "${RUN_ID:?}" "${RUN_ACTOR:?}" "${HEAD_OWNER:?}" "${HEAD_SHA:?}" "${BASE_BRANCH:?}"

refuse() {
  echo "image-push: refusing to push - $1" >&2
  exit 1
}

if "$SCRIPT_DIR/can-push.sh" "$RUN_ACTOR" "$HEAD_OWNER"; then
  echo "image-push: ${RUN_ACTOR} and ${HEAD_OWNER} can push to ${GITHUB_REPOSITORY}; no approval needed"
  exit 0
fi

# GitHub records these itself, so the run can't claim an approval it didn't get.
approvers="$(gh api "repos/${GITHUB_REPOSITORY}/actions/runs/${RUN_ID}/approvals" \
  --jq '[.[] | select(.state == "approved" and any(.environments[]; .name == "image-push")) | .user.login] | join(" ")')" \
  || refuse "could not read the approvals of run ${RUN_ID}"
[ -n "$approvers" ] || refuse "nobody approved the image-push environment for run ${RUN_ID}"

# A pull request runs its own copy of the workflows, so with .github/ changed
# the approved build steps may not be the ones that ran.
files="$(gh api "repos/${GITHUB_REPOSITORY}/compare/${BASE_BRANCH}...${HEAD_SHA}" \
  --jq '.files[] | .filename, (.previous_filename // empty)')" \
  || refuse "could not list the files changed in ${HEAD_SHA}"
[ -n "$files" ] || refuse "${HEAD_SHA} changes no files"
# The API stops at 300 files without saying so.
[ "$(wc -l <<< "$files")" -lt 300 ] || refuse "${HEAD_SHA} changes too many files to check"
if grep -q '^\.github/' <<< "$files"; then
  refuse "${HEAD_SHA} changes .github/; a maintainer can push the branch to ${GITHUB_REPOSITORY} instead"
fi

echo "image-push: run ${RUN_ID} was approved by ${approvers}"
