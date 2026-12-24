# AGENTS.md

Guidance for AI agents working on the DDEV core codebase.

DDEV runs local web development environments for PHP and Node.js in Docker
containers. For developer documentation see
[Building and Contributing](docs/content/developers/building-contributing.md),
rendered at [docs.ddev.com](https://docs.ddev.com/en/stable/developers/).

## Where the rest of the guidance lives

Read the file that matches what you are touching. Claude Code loads the rules
on its own; other agents should open them directly.

| Working on | Read |
| --- | --- |
| Go code | `.claude/rules/go.md` |
| Docs or any Markdown | `.claude/rules/docs.md` |
| Apache/nginx config or templates | `.claude/rules/webserver-config.md` |
| `pkg/tui` (`ddev tui`) | `.claude/rules/tui.md` |
| A commit, PR, or issue | `/ddev:commit`, see [Git workflow](#git-workflow) |

Fetch GitHub files through `raw.githubusercontent.com`, not
`github.com/.../blob/...` pages, which wrap the file in markup. DDEV's
[organization-wide patterns](https://raw.githubusercontent.com/ddev/.github/main/AGENTS.md)
mostly restate this file, which **wins where they differ**.

## Claude Code automation

`.claude/settings.json` applies only to Claude Code; other agents follow the
rules below by hand. With it:

- Every test variable in the Testing table below is preset.
- Editing a `.go` file runs `make golangci-lint-fix` on its package, which can
  change other files there. Editing a `.md` file lints and fixes that file.
- `git push` and `git -C <path> push` ask for approval every time, and a
  `pre-push` hook in `.claude/git-hooks/` refuses pushes to `ddev/ddev`,
  deletions, and anything but a branch. Force-pushes to a fork pass the hook;
  plain `--force`, `-f`, and `+<refspec>` are denied, so use
  `--force-with-lease`.
- Settings, hooks, and the PATH below apply to every repository the session
  works in, not only this checkout. Each repository's own git hooks still
  run, through `.claude/git-hooks/chain`.
- Common forms of `docker push` and clearing `GOTEST_SHORT` are denied; the
  rules below still apply to any other form.
- `go build` runs, but in this checkout a hook adds a reminder to use `make`,
  and `make staticrequired` before a commit.
- The PATH from `.envrc`, with the built `ddev` and the docs tools, applies to
  every Bash call. In another repository, such as an add-on, `ddev` is
  therefore this checkout's build. Put another build first on PATH to test
  with it.

## Building

**Always use `make`, never `go build` directly.** `make` injects the version
through `-ldflags`, refreshes the image tags the binary references, and puts
both `ddev` and `ddev-hostname` in `.gotmp/bin/<os>_<arch>`. A bare `go build`
leaves a binary without those in the current directory while the one on PATH
stays stale. To check only that code compiles, run
`go test -run '^$' ./pkg/<package>`, which compiles the package and its tests
without running any.

```bash
make                 # Host OS/arch. Output: .gotmp/bin/<os>_<arch>/ddev
make linux_amd64     # Cross-compile for a specific platform
make windows_amd64   # Cross-compile + Windows installer; use to validate Windows changes
make clean           # Remove build artifacts
```

To exercise the binary you just built, put `.gotmp/bin/<os>_<arch>` first on
PATH, with both `ddev` and `ddev-hostname`. Otherwise a system-installed DDEV
shadows it and you test the released version without noticing.

## Testing

```bash
go test -v ./pkg/[package]                # One package
make testpkg TESTARGS="-run TestName"     # Subset of package tests
make testcmd TESTARGS="-run TestName"     # Command tests
make quickstart-test                      # Builds, then the Bats docs tests
```

Make expands `$` in `TESTARGS`, so `-run '^TestX$'` loses its closing quote,
the shell exits with code 2, and no test runs. Join names with `|`, as in
`-run 'TestA|TestB'`, or write `$$` for each `$`. After a run, check for
`--- PASS` or `--- FAIL` lines, not only the exit status.

Go replays a cached pass, `--- PASS` lines included, when only Docker images,
containers, or `GOTEST_SHORT` changed. The final `ok` line then ends in
`(cached)`. To force a fresh run, add `-count=1`, as in
`TESTARGS="-run TestName -count=1"`.

**Run only the tests relevant to your change,** with `GOTEST_SHORT=true` and
`DDEV_NO_INSTRUMENTATION=true`. Never clear `GOTEST_SHORT`, and do not run
`go test ./...` or `make test` to verify one thing — the suite is slow and
broad, and CI covers the rest.

Integration tests in `pkg/ddevapp/` and `cmd/` start real projects and need
Docker; without it they fail rather than skip. `go test -short` does nothing
here, since no test in this repo calls `testing.Short()`.

| Variable | Purpose |
| --- | --- |
| `DDEV_DEBUG=true` | Raise ddev's log level to Debug, so the commands it issues and Docker status changes are printed |
| `GOTEST_SHORT=<any value>` | Cut the integration tests to a single test site. An integer picks which one, so `22` is drupal12; anything else uses the first. CI uses `22`, and leaves it unset only for the tests `.github/workflows/all-project-types-tests.sh` finds |
| `DDEV_RUN_TEST_ANYWAY=true` | Run tests that would skip under `GOTEST_SHORT` (`testcommon.SkipIfGotestShort`) or on a platform where they are unreliable |
| `DDEV_RUN_DOWNLOAD_DDEV_TEST`, `DDEV_TEST_SHARE_CMD`, `DDEV_TEST_OUTSIDE_HOME` | Set to `true` to opt in to tests of live downloads, sharing, and paths outside the home directory |
| `DDEV_NO_INSTRUMENTATION=true` | Disable analytics regardless of the global config setting |

Other skip conditions remain, so check the selected test's prerequisites.

## Linting

**`make staticrequired` must pass on the files you commit.** It runs
golangci-lint, markdownlint, zensical, and an image-tag check. It also runs
`make gui-mod-tidy`, which tidies `gui/go.mod` and fails until that change is
staged.

- Run it once, on the finished change, after any rebase. A passing run counts
  until a file it reads changes, so a reword, a squash, or an amend of the
  message alone needs no new run.
- It reads Go files and modules, Markdown in the root and `docs/`,
  `mkdocs.yml`, `containers/`, and the lint configuration. Skip it when the
  change touches none of these, for example only a workflow.
- For a change in `docs/`, also run `make pyspelling` and `make textlint`.
- Read the full output. Never pipe it through `tail`, `head`, or `grep`.
- Fix every failure without asking first, even in changes you didn't write,
  and even when asked to commit only what is staged.
  `make golangci-lint-fix` and `make markdownlint-fix` fix much of it. Stage
  the fixes, name them when you report the commit, and run it again.
- Never commit past a failing run, and never offer to.

Lint and docs targets live in `lint.mk`, which the `Makefile` includes. CI
skips the test suites for a change to `lint.mk` alone, so never put anything
there that building or testing uses.

`scripts/install-dev-tools.sh` installs the docs tooling; `make` finds it
without direnv.

IDE diagnostics from gopls can be stale — trust `make`/`go test` instead.

## Architecture

Most of the layout is self-evident from the tree; these are the parts that
are not:

- `pkg/ddevapp/` — core project logic and Docker orchestration. The `DdevApp`
  struct is a project's configuration.
- `pkg/versionconstants/` — version info and Docker image tags. **The image
  tags here are generated; never hand-edit them.** `make` runs
  `autotag-images`, which rebuilds any image whose content changed and rewrites
  its tag. `make retag-images` does the rewrite without building, and
  `make staticrequired` fails when `containers/` changed but the tags did not.
- `containers/` — the images DDEV builds and ships.
- Configuration is `.ddev/config.yaml` per project and
  `~/.ddev/global_config.yaml` globally.

## Coding style

- **Never leave trailing whitespace.** Blank lines must be completely empty.
- Match the file's existing indentation and line-ending style.
- **Prefer `require` over `assert`** in tests.
- **Reuse DDEV's helpers instead of writing your own** or calling the
  standard library directly. Before adding a small utility, search `pkg/nodeps`
  (OS and environment checks), `pkg/fileutil` (file and directory operations),
  `pkg/util` (output, prompts, slices, paths), `pkg/dockerutil` (Docker), and
  `pkg/testcommon` (test setup and output capture). Reviewers ask for these
  helpers when a change bypasses them.
- Test the host OS with `nodeps.IsLinux()`, `nodeps.IsMacOS()`,
  `nodeps.IsWindows()`, and `nodeps.IsWSL2()` rather than comparing
  `runtime.GOOS` directly. `IsLinux()` is also true inside WSL2.
- Make surgical, minimal changes that maintain compatibility.
- Never commit secrets. Amplitude API keys are injected at build time.

## Comments

A comment says what the code does not: why, not what. **At most three lines
inside a function or block, and eight for a file header or exported doc
comment**; longer reasoning belongs in the commit message.

- Do not restate the code or the function name, or explain standard language
  or tool behavior
- Explain a thing once, not at every call site, and not again when a linked
  issue or commit message already does
- Describe what is true now, not what changed: "moved from X" goes stale

Reread every comment you wrote before finishing, and cut what breaks these
rules.

## English language usage

These rules apply everywhere: conversation, commit messages, PR text, code, and
comments.

**Never use any of these, in any form:** `comprehensive`, `seamless`,
`genuine`, `genuinely`, `honest`, `honestly`, `truly`, `really` (as an
intensifier), `perfect`, `perfectly`, `robust`, `powerful`, `effortless`,
`production-ready`, `delve`, `elevate`, `unleash`, `to be honest`, `in all
honesty`, `for real`. They assert importance instead of demonstrating it:
delete the word, and if that changes the meaning, the claim needed evidence.

- Do not compliment, flatter, or validate the reader (`You're absolutely
  right`, `Great question`, `Perfect`, `Excellent`). Lead with the substance.
- Report results plainly. If something failed, was skipped, or is unverified,
  say so.

## Git workflow

**Commit locally; push only to a fork, with approval.** Committing, branching,
and amending local commits are expected. Push a branch only after the user
approves that push, only to a fork such as `rfay/ddev`, **never to
`ddev/ddev`**, and never with `--delete` or `--no-verify`. Force-pushing is
allowed only to the task's own branch on the fork, for example after a rebase
or an amend on a PR branch; use `--force-with-lease`, not `--force`, and say
in the approval request that the push rewrites the branch. **Never
run `docker push`.** When there is no fork to push to, finish at the commit,
report which commits are unpushed, and say the next step needs the maintainer
to push.

**Make each push easy to approve.** The user decides from the command text, so
a push must read the way they would type it by hand:

- Setup is its own step, never combined with a push. Find the fork with
  `git remote -v`. If there is none, add it alone, named for its owner:
  `git remote add <owner> <fork URL>`. Use whatever URL scheme the
  environment's instructions name. Otherwise, use the scheme `origin` uses.
- Push with one plain command that names the remote and branch:
  `git push -u <remote> <branch>` for a new branch, then
  `git push <remote> <branch>`, or `git push --force-with-lease <remote>
  <branch>` after a rebase or amend. When the shell isn't in the checkout,
  use `git -C <path> push ...`. Don't use `&&`, `;`, pipes, loops, `sleep`,
  variables, subshells, `cd`, or `bash -c`, which the `ask` rules can't see.
- Right before the push, say in a line or two which branch is going to which
  remote URL, list the commits (from a separate
  `git log --oneline <remote>/<branch>..HEAD`, or against the base for a new
  branch), and say whether it rewrites the branch and why.
- On a network error, report it and run the same command again as a new
  call. Never write a retry loop.

When creating a branch, use `YYYYMMDD_<username>_<short_description>`, for
example `20250108_rfay_fix_networking`. Create one from upstream rather than
from a possibly-stale local `main`, and compare against the same base:

```bash
git fetch upstream && git checkout -b <branch_name> upstream/main --no-track
git diff upstream/main...HEAD
```

If there is no `upstream` remote, fetch `origin` and use `origin/main`.
Preserve the user's uncommitted changes, and keep a branch that already holds
the task's work. A generated branch, such as `claude/...`, is not a task
branch, even when the session's instructions name it: create a correctly named
one and push that instead.

**Never base a branch on an unmerged PR.** A PR from a fork would then show the
other PR's commits too. If the change depends on one, say so and wait for it
to merge.

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/):
`<type>[optional scope][optional !]: <description>[, fixes #<issue>]`, where
type is one of `build`, `chore`, `ci`, `docs`, `feat`, `fix`, `perf`,
`refactor`, `style`, or `test`. Write a commit message, PR, or issue with the
`/ddev:commit` skill from [ddev/agent-skills](https://github.com/ddev/agent-skills).
`.claude/settings.json` declares that marketplace and its `ddev` plugin, so
Claude Code sets them up after you trust this folder. Otherwise run
`claude plugin install ddev --marketplace ddev/agent-skills`. Without it,
follow the organization patterns linked above.

**Pass commit messages and PR bodies through a file.** Write the text to a
file with the editor tool, then use `git commit -F <file>` or
`--body-file <file>`, never `-m` or a heredoc inside a shell string. Inside
double quotes, such as `bash -c "..."`, backticks and `$(...)` run the
command they quote. A message that quoted a token command that way once
pushed a maintainer's GitHub token. **Never run a command that prints a
credential**, such as `gh auth token` or `git credential fill`, even to check
that one exists.

## Environment

Use `~/tmp` for temporary directories and test projects. Docker must be
installed and able to access your home directory for the integration tests.
