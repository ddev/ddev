#!/usr/bin/env bash
# shellcheck shell=bash
# A commit subject carrying `[only <name> ...]` makes every test pipeline that
# is not named exit 0 before running anything, so a mistyped name runs no tests
# at all while CI still looks green. This fails when a name is one that no
# pipeline answers to.
#
# Subjects come in as arguments; .github/workflows/only-tag.yml passes the pull
# request title, which is the subject after a squash merge, and the head commit
# subject, which is what a branch build reads:
#   scripts/check-only-tag.sh "${PR_TITLE}" "$(git log -1 --pretty=%s)"
#
# A name is known only if something actually reads the tag by that name: a
# GitHub workflow that calls test-skip-check.yml, named by its file, and a
# Buildkite pipeline that sources lib-only.sh, named by the slug in its
# buildkite.com URL (macos-colima_vz.yml is the macos-colima-vz pipeline). The
# perf pipelines read neither, so naming one of them runs nothing and is
# reported.
set -euo pipefail

if (($# == 0)); then
  echo "usage: ${0##*/} <subject> [subject ...]" >&2
  exit 2
fi

root=$(git rev-parse --show-toplevel 2>/dev/null || pwd)
readonly root

known=()
for file in "${root}"/.github/workflows/*.yml; do
  [[ -e ${file} ]] || continue
  grep -q 'test-skip-check\.yml' "${file}" || continue
  file=${file##*/}
  known+=("${file%.yml}")
done
for file in "${root}"/.buildkite/*.yml; do
  [[ -e ${file} ]] || continue
  # The Windows pipelines run test.cmd / installer-test.cmd, which call the .sh
  # entry scripts in bash, so they read the tag too.
  grep -qE 'test\.(sh|cmd)|installer-test\.(sh|cmd)' "${file}" || continue
  slug=$( { grep -o 'buildkite\.com/ddev/[^/]*/settings' "${file}" || true; } | head -1 | cut -d/ -f3)
  [[ -n ${slug} ]] || continue
  known+=("${slug}")
done

unknown=()
checked=0
for subject in "$@"; do
  [[ ${subject} =~ \[only[[:space:]]+([^]]+)\] ]] || continue
  checked=$((checked + 1))
  # lib-only.sh matches whole words between spaces, so a comma is part of the
  # name: `[only macos-lima, macos-orbstack]` skips Lima and never runs it.
  read -r -a requested <<<"${BASH_REMATCH[1]}"
  for name in "${requested[@]}"; do
    [[ -z ${name} ]] && continue
    found=0
    for knownName in "${known[@]}"; do
      if [[ ${knownName} == "${name}" ]]; then
        found=1
        break
      fi
    done
    ((found)) || unknown+=("${name}")
  done
done

if ((${#unknown[@]} > 0)); then
  {
    echo "Unknown [only ...] name: ${unknown[*]}"
    echo "This tag makes every test pipeline it does not name exit without running tests,"
    echo "so a name that no pipeline answers to runs no tests while CI stays green."
    echo "Known names: the GitHub workflows that call test-skip-check.yml, and the"
    echo "Buildkite slugs of the pipelines that source .buildkite/lib-only.sh."
  } >&2
  exit 1
fi

if ((checked == 0)); then
  echo "No [only ...] tag to check."
else
  echo "The [only ...] names are known: ${#known[@]} of them."
fi
