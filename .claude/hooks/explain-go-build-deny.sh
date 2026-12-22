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
# `go build` at the start of the command or of a subcommand, after optional
# VAR=value assignments.
start='(^|[;&|({]|\$\()[[:space:]]*'
assignments='([A-Za-z_][A-Za-z0-9_]*=[^[:space:]]*[[:space:]]+)*'
if ! grep -Eq "${start}${assignments}go[[:space:]]+build([[:space:]]|$)" <<<"$command"; then
  exit 0
fi
# Only block when the command runs in this checkout. macOS realpath has no -m,
# so resolve paths with cd.
project=$(cd "${CLAUDE_PROJECT_DIR:-.}" && pwd -P) || exit 0
cd "${cwd:-.}" || exit 0
# cwd is from before the command runs, so follow a leading `cd <dir> &&`.
# A directory that can't be resolved leaves cwd in charge.
cd_re='^[[:space:]]*cd[[:space:]]+([^;&|[:cntrl:]]*[^;&|[:space:]])[[:space:]]*(&&|;|'$'\n'')'
if [[ $command =~ $cd_re ]]; then
  dir=${BASH_REMATCH[1]}
  case "$dir" in
  \"*\" | \'*\') dir=${dir:1:${#dir}-2} ;;
  esac
  case "$dir" in
  \~ | \~/*) dir=$HOME${dir:1} ;;
  "\$HOME" | "\$HOME/"*) dir=$HOME${dir:5} ;;
  esac
  cd "$dir" >/dev/null 2>&1 || true
fi
here=$(pwd -P)
case "$here/" in
"$project"/*) ;;
*) exit 0 ;;
esac
cat >&2 <<'EOF'
go build is denied in this repository; the tool is not missing. Build with make, which writes ddev to .gotmp/bin/<os>_<arch>. To check only that code compiles, run go test -run '^$' ./pkg/<package>. See "Building" in AGENTS.md.
EOF
exit 2
