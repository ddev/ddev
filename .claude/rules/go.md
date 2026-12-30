---
paths:
  - "**/*.go"
---

# Go code in DDEV

## Windows

Tests that pass on macOS or Linux say nothing about these two, so check each
change that builds a host path or parses text:

- **Paths.** Use `filepath` for host paths, and `path` only inside a container,
  in URLs, and for embed paths. golangci-lint misses `path.Join` and a manual
  `"/"` join on a host path.
- **Line endings.** Windows tools write CRLF. Trim both characters, as in
  `strings.TrimRight(s, "\r\n")`, keep other whitespace that matters, and never
  assume the width of a line ending in an offset.

golangci-lint, in `make` and in the edit hook, skips files for other platforms,
but CI lints them. After changing a `_windows.go` file or a `//go:build`
constraint, lint its package for that platform too:
`GOOS=windows golangci-lint run ./winpkg/...`. To validate a Windows change,
run `make windows_amd64`, which also builds the installer.

## Helpers

Reuse DDEV's helpers instead of writing your own or calling the standard
library: search `pkg/nodeps` (OS and environment checks), `pkg/fileutil` (files
and directories), `pkg/util` (output, prompts, slices, paths),
`pkg/dockerutil`, and `pkg/testcommon` (test setup, output capture). For
example, use `nodeps.IsWindows()`, not `runtime.GOOS`. `nodeps.IsLinux()` is
also true inside WSL2; check that with `nodeps.IsWSL2()`.

When a gopls MCP server or LSP is connected, find a function's callers through
its references before changing its signature or behavior: grep also matches
longer names, such as `GetDockerClientInfo` for `GetDockerClient`. To locate
code, grep `pkg/` and `cmd/`, because symbol search returns mostly `vendor/`.
Its diagnostics can be stale, so trust `make` and `go test` instead.

## Tests

Use `require`, not `assert`. To check only that code compiles, run
`go test -run '^$' ./pkg/<package>`.

Integration tests in `pkg/ddevapp/` and `cmd/` start real projects. They need a
Docker that can access your home directory; without it they fail rather than
skip. `go test -short` does nothing here.

`GOTEST_SHORT` cuts them to one test site: an integer picks which one (`22`,
used by CI, is drupal12), and any other value takes the first.
`DDEV_RUN_TEST_ANYWAY=true` runs the tests that skip because of it or because a
platform is unreliable. `DDEV_DEBUG=true` prints the commands that ddev runs.
