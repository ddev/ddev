#!/usr/bin/env bash
# can-push.sh <login> [<login> ...]
#
# Exits 0 only if every named user can already push to $GITHUB_REPOSITORY.
# Anything else, including an organization or a failed lookup, exits 1, so
# the caller falls back to asking for approval.
#
# Env:
#   GH_TOKEN, GITHUB_REPOSITORY

set -eu -o pipefail

if [ "$#" -eq 0 ]; then
  echo "Usage: $0 <login> [<login> ...]" >&2
  exit 2
fi

for login in "$@"; do
  if ! [[ "$login" =~ ^[A-Za-z0-9][A-Za-z0-9_-]*$ ]]; then
    echo "can-push.sh: '${login}' is not a user who can push" >&2
    exit 1
  fi
  if ! permission="$(gh api "repos/${GITHUB_REPOSITORY}/collaborators/${login}/permission" --jq .permission)"; then
    echo "can-push.sh: could not look up ${login}'s permission" >&2
    exit 1
  fi
  # GitHub reports the maintain role as write, and triage as read.
  case "$permission" in
    admin | write) ;;
    *)
      echo "can-push.sh: ${login} has '${permission}' permission" >&2
      exit 1
      ;;
  esac
done
