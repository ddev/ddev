#!/usr/bin/env bash
# PreToolUse hook that blocks `go build` in this checkout and says to use
# make instead. A deny rule in .claude/settings.json can't do this: it
# applies in every directory, so it also blocked `go build` in other
# repositories the same session works on.
#
# Claude Code also runs this hook for any command it can't parse, whatever
# the `if` filter says, so check the command here and let everything else
# through.
input=$(cat)
command=$(jq -r '.tool_input.command // empty' <<<"$input" 2>/dev/null) || exit 0
cwd=$(jq -r '.cwd // empty' <<<"$input" 2>/dev/null) || exit 0
# `go build` at the start of the command, of a subcommand, or of a quoted
# `bash -c` script, after optional VAR=value assignments.
start='(^|[;&|({"'"'"']|\$\()[[:space:]]*'
assignments='([A-Za-z_][A-Za-z0-9_]*=[^[:space:]]*[[:space:]]+)*'
if ! grep -Eq "${start}${assignments}go[[:space:]]+build([[:space:]]|$)" <<<"$command"; then
  exit 0
fi
# Only block when the command runs in this checkout.
project=$(realpath -m "${CLAUDE_PROJECT_DIR:-.}")
here=$(realpath -m "${cwd:-.}")
case "$here/" in
"$project"/*) ;;
*) exit 0 ;;
esac
cat >&2 <<'EOF'
go build is denied in this repository; the tool is not missing. Build with make, which writes ddev to .gotmp/bin/<os>_<arch>. To check only that code compiles, run go test -run '^$' ./pkg/<package>. See "Building" in AGENTS.md.
EOF
exit 2
