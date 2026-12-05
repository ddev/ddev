---
paths:
  - "**/*.go"
---

# Go code in DDEV

## Windows compatibility

Two mistakes account for nearly all Windows breakage here, and neither shows up
on the machine where the change is written — passing tests on macOS or Linux is
not evidence either way.

**`path` vs `path/filepath`.** Use `filepath` for host paths, and `path` only
for paths inside a container, URLs, and embed paths. golangci-lint flags the
other `path` functions, but not `path.Join` or a manual `"/"` join on a host
path.

**Line endings.** Windows tools can produce CRLF. When removing line endings
from command output or text files, handle both `\r` and `\n`, for example
`strings.TrimRight(s, "\r\n")` for trailing line endings. Preserve other
whitespace and file contents when they are significant. Avoid offsets or
substring lengths that assume a fixed line-ending width.

When a change builds a host path or parses text by offset, check it against
both rules before moving on.

## OS-specific files

golangci-lint checks only the files that build for its `GOOS`, so `make`
and the edit hook skip files for other platforms; CI lints each one. After
changing a file with an OS suffix such as `_windows.go` or a `//go:build`
constraint, lint its package for that platform too, for example
`GOOS=windows golangci-lint run ./winpkg/...`.

## gopls

When a gopls MCP server or LSP is connected, find a function's callers through
its references before changing its signature or behavior. Helpers like
`dockerutil.GetDockerClient` have dozens of callers, and a grep also matches
longer names such as `GetDockerClientInfo`. Symbol search returns mostly
`vendor/` results, so grep in `pkg/` and `cmd/` is often quicker for locating
code. Diagnostics are a fast first check; `make` and `go test` have the final
word.

## Comments

The rules and the length budget in `AGENTS.md` apply here unchanged. Two Go
specifics:

Blank lines inside a doc comment are the normal way to keep a long one
readable, but not a license to exceed the eight-line budget.

A test's name and assertions already say what is being tested. Comment only
what they do not show — a non-obvious setup step, or why the test skips under
some condition.
