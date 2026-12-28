#!/usr/bin/env bash
# check_fork_approval_test.sh - unit tests for check-fork-approval.sh and
# can-push.sh, with a stub `gh` that applies the real --jq filters.
# Run with:
#   containers/check_fork_approval_test.sh

set -eu -o pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/bin"
cat > "$WORK/bin/gh" <<'STUB'
#!/usr/bin/env bash
# gh api <endpoint> --jq <filter>
case "$2" in
  */collaborators/*/permission) login="${2%/permission}"; file="permission-${login##*/}" ;;
  */actions/runs/42/approvals) file=approvals ;;
  */compare/main...abc123) file=compare ;;
  *) echo "unexpected endpoint $2" >&2; exit 1 ;;
esac
[ -f "$STUB_DIR/$file" ] || { echo "HTTP 404" >&2; exit 1; }
jq -r "$4" "$STUB_DIR/$file"
STUB
chmod +x "$WORK/bin/gh"

export PATH="$WORK/bin:$PATH" STUB_DIR="$WORK/data"
export GITHUB_REPOSITORY=ddev/ddev RUN_ID=42 HEAD_SHA=abc123 BASE_BRANCH=main

FAILURES=0

APPROVED='[{"state":"approved","environments":[{"name":"image-push"}],"user":{"login":"maintainer"}}]'
IMAGE_ONLY='{"files":[{"filename":"containers/ddev-webserver/Dockerfile"}]}'

reset() {
  rm -rf "$STUB_DIR"
  mkdir -p "$STUB_DIR"
  echo '{"permission":"admin"}' > "$STUB_DIR/permission-maintainer"
  echo '{"permission":"write"}' > "$STUB_DIR/permission-writer"
  echo '{"permission":"read"}' > "$STUB_DIR/permission-outsider"
  echo '[]' > "$STUB_DIR/approvals"
  echo "$IMAGE_ONLY" > "$STUB_DIR/compare"
}

# check <pass|refuse> <actor> <fork owner> <description>
check() {
  local want="$1" got=refuse
  if RUN_ACTOR="$2" HEAD_OWNER="$3" "$SCRIPT_DIR/check-fork-approval.sh" > "$WORK/out" 2>&1; then
    got=pass
  fi
  if [ "$got" = "$want" ]; then
    echo "PASS: $4"
  else
    echo "FAIL: $4 (wanted ${want}, got ${got})" >&2
    cat "$WORK/out" >&2
    FAILURES=$((FAILURES + 1))
  fi
}

reset
check pass maintainer maintainer "a maintainer's own fork needs no approval"
check pass maintainer writer "two people who can push need no approval"
check refuse outsider outsider "an unapproved run from an outsider"
check refuse maintainer outsider "a maintainer acting on an outsider's pull request"
check refuse outsider maintainer "an outsider pushing to a maintainer's fork"
check refuse maintainer some-org "a fork owned by an organization"
check refuse 'dependabot[bot]' maintainer "a bot"
check refuse '../../x' maintainer "a login that isn't one"

echo '{"files":[{"filename":".github/workflows/x.yml"}]}' > "$STUB_DIR/compare"
check pass maintainer maintainer "a maintainer may change .github/"

reset
echo "$APPROVED" > "$STUB_DIR/approvals"
check pass outsider outsider "an approved run that changes only an image"
check pass maintainer some-org "an approved run from an organization's fork"

echo '{"files":[{"filename":"containers/x"},{"filename":".github/workflows/x.yml"}]}' > "$STUB_DIR/compare"
check refuse outsider outsider "an approved run that changes .github/"
echo '{"files":[{"filename":"x.yml","previous_filename":".github/workflows/x.yml"}]}' > "$STUB_DIR/compare"
check refuse outsider outsider "an approved run that moves a file out of .github/"
jq -n '{files: [range(300) | {filename: "f\(.)"}]}' > "$STUB_DIR/compare"
check refuse outsider outsider "an approved run whose file list may be cut short"
echo '{"files":[]}' > "$STUB_DIR/compare"
check refuse outsider outsider "an approved run with no changed files"
rm "$STUB_DIR/compare"
check refuse outsider outsider "an approved run whose files can't be listed"

reset
echo "${APPROVED/approved/rejected}" > "$STUB_DIR/approvals"
check refuse outsider outsider "a rejected run"
echo "${APPROVED/image-push/github-pages}" > "$STUB_DIR/approvals"
check refuse outsider outsider "an approval for another environment"
rm "$STUB_DIR/approvals"
check refuse outsider outsider "approvals that can't be read"

if [ "$FAILURES" -eq 0 ]; then
  echo "All check_fork_approval_test.sh checks passed."
else
  echo "$FAILURES check_fork_approval_test.sh check(s) failed." >&2
  exit 1
fi
