#!/usr/bin/env bash
# PreToolUse hook that lets `go build` run and reminds Claude to use make for
# DDEV. The match is loose, since a stray reminder costs nothing.
#
# Claude Code also runs this hook for any command it can't parse, whatever
# the `if` filter says, so check for `go build` here too.
input=$(cat)
command=$(jq -r '.tool_input.command // empty' <<<"$input" 2>/dev/null) || exit 0
cwd=$(jq -r '.cwd // empty' <<<"$input" 2>/dev/null) || exit 0
case "$cwd/" in
"$CLAUDE_PROJECT_DIR"/*) ;;
*) exit 0 ;;
esac
if ! grep -Eq '(^|[^[:alnum:]_-])go[[:space:]]+build([[:space:]]|$)' <<<"$command"; then
  exit 0
fi
jq -n --arg context "If this go build was for DDEV itself, use make instead: it sets the version and writes ddev to .gotmp/bin/<os>_<arch>, which is on PATH. Remove any binary go build left in the checkout. To check only that code compiles, run go test -run '^\$' ./pkg/<package>. Before a commit, run make staticrequired as AGENTS.md says. Ignore this for other repositories." \
  '{hookSpecificOutput: {hookEventName: "PreToolUse", additionalContext: $context}}'
