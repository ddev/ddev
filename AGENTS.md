# AGENTS.md

Guidance for AI agents working on the DDEV core codebase.

DDEV runs local web development environments for PHP and Node.js in Docker
containers. Developer documentation starts at
[Building and Contributing](docs/content/developers/building-contributing.md).

## Where the rest of the guidance lives

Read the file that matches what you are touching. Claude Code loads a rule
on its own when you read or edit a file it covers. Otherwise, and in other
agents, open it directly.

| Working on | Read |
| --- | --- |
| Go code, or running Go tests | `.claude/rules/go.md` |
| Docs or any Markdown | `.claude/rules/docs.md` |
| `containers/` or image tags | `.claude/rules/images.md` |
| Apache/nginx config or templates | `.claude/rules/webserver-config.md` |
| `pkg/tui` (`ddev tui`) | `.claude/rules/tui.md` |
| A commit, PR, or issue | `/ddev:commit`, `/ddev:pr` or `/ddev:issue`, see [Git workflow](#git-workflow) |

This file **wins** over DDEV's
[organization-wide patterns](https://raw.githubusercontent.com/ddev/.github/main/AGENTS.md).

## Claude Code automation

`.claude/settings.json` applies only to Claude Code; other agents follow the
rules below by hand. With it:

- `GOTEST_SHORT`, `DDEV_NO_INSTRUMENTATION`, `DDEV_RUN_TEST_ANYWAY` and the
  opt-in test variables are preset.
- Editing a `.go` file runs `make golangci-lint-fix` on its package, which can
  change other files there. Editing a `.md` file lints and fixes that file.
- `git push` asks for approval every time. Pushes to `ddev/ddev`, tags,
  deletions, `--no-verify` and plain `--force` are refused. The other push
  rules below are yours to follow.
- Settings, hooks, and the PATH from `.envrc` apply to every repository the
  session works in. In another one, such as an add-on, `ddev` is therefore
  this checkout's build. Put another build first on PATH to test with it.

## Building

Use `make`, not `go build`: it sets the version, refreshes the image tags, and
writes `ddev` and `ddev-hostname` to `.gotmp/bin/<os>_<arch>`. Put that
directory first on PATH to test your build, or a system-installed DDEV shadows
it without a warning. Claude Code sessions have it there already.

## Testing

```bash
go test -v ./pkg/[package]                # One package
make testpkg TESTARGS="-run TestName"     # Subset of package tests
make testcmd TESTARGS="-run TestName"     # Command tests
make quickstart-test                      # Builds, then the Bats docs tests
```

**Run only the tests relevant to your change,** with `GOTEST_SHORT=true` and
`DDEV_NO_INSTRUMENTATION=true`. Never clear `GOTEST_SHORT`, and do not run
`go test ./...` or `make test` to verify one thing — the suite is slow and
broad, and CI covers the rest.

Run several tests with `TESTARGS='-run "TestA|TestB"'`. Make eats a single `$`,
and then no test runs, so write `$$` in single quotes: `TESTARGS='-run ^TestA$$'`.
Look for `--- PASS` or `--- FAIL` lines, not only the exit status.

Go replays a cached pass, `--- PASS` lines included, when only Docker images,
containers or `GOTEST_SHORT` changed; the `ok` line then ends in `(cached)`.
Add `-count=1` for a fresh run.

Run integration tests one at a time: they share one Docker engine, and some
power off every running project.

Put test projects and temporary files in `~/tmp`, not `/tmp`: some Docker
providers, such as Lima, mount only your home directory.

## Linting

**`make staticrequired` must pass on the files you commit.**

- Run it once, on the finished change, after any rebase. A passing run counts
  until a file it reads changes, so a reword, a squash, or an amend of the
  message alone needs no new run.
- It reads Go files and modules, Markdown in the root and `docs/`,
  `mkdocs.yml`, `containers/`, and the lint configuration. Skip it when the
  change touches none of these, for example only a workflow.
- For a change in `docs/`, also run `make pyspelling` and `make textlint`, and
  for `README.md`, `make textlint`. Run all of these at the same time.
- Read the full output. Never pipe it through `tail`, `head`, or `grep`.
- Fix every failure without asking first, even in changes you didn't write,
  and even when asked to commit only what is staged.
  `make golangci-lint-fix` and `make markdownlint-fix` fix much of it. Stage
  the fixes, name them when you report the commit, and run it again.
- Never commit past a failing run, and never offer to.

## Coding style and comments

- Make surgical, minimal changes that maintain compatibility.
- Never leave trailing whitespace.
- Never commit secrets. Amplitude API keys are injected at build time.

A comment says what the code does not: why, not what. Most code needs none, and
one short line is usually enough. **At most three lines inside a function or
block, and eight, blank lines included, for a file header or exported doc
comment**; longer reasoning belongs in the commit message.

- Do not restate the code, the function name or what a test asserts, or explain
  standard language or tool behavior
- Explain a thing once, not at every call site, and not again when a linked
  issue or commit message already does
- Describe what is true now, not what changed: "moved from X" goes stale

Reread every comment you wrote before finishing, and cut what breaks a rule.

## English language usage

In conversation, commit messages, PR text, docs, code and comments, never use
any form of: `comprehensive`, `seamless`, `genuine`, `honest`, `truly`,
`really` (as an intensifier), `perfect`, `robust`, `powerful`, `effortless`,
`production-ready`, `tremendous`, `dramatically`, `revolutionary`, `delve`,
`elevate`, `unleash`, `for real`. They assert importance instead of showing it:
delete the word, and if that changes the meaning, the claim needed evidence.

Lead with the substance, and say what failed, was skipped, or is unverified.

## Git workflow

**Commit locally; push only to a fork, with approval.** Committing, branching,
and amending local commits are expected. Push a branch only after the user
approves that push, only to a fork such as `rfay/ddev`, **never to
`ddev/ddev`**, and never with `--delete` or `--no-verify`. Force-push only the
task's own branch on the fork, with `--force-with-lease`, not `--force`, and
say in the approval request that the push rewrites the branch. With no fork to
push to, finish at the commit, report which commits are unpushed, and say the
next step needs the maintainer to push.

**Never publish an image**, with `docker push`, `make push` or `make PUSH=true`.

**Make each push easy to approve.** The user decides from the command text, so
use one plain command that names the remote and branch, such as
`git push -u <remote> <branch>`, or `git -C <path> push ...` from another
directory. Don't use `&&`, `;`, pipes, loops, `sleep`, variables, subshells,
`cd`, or `bash -c`, which the `ask` rules can't see. Before the push, name the
branch and the remote URL, list the commits, and say whether it rewrites the
branch and why. If the fork has no remote, add one in a separate step, named
for its owner, with the URL scheme that the environment's instructions name or
that `origin` uses. On a network error, report it and run the same command
again as a new call. Never write a retry loop.

Name branches `YYYYMMDD_<username>_<short_description>`. Create them from
`upstream`, or from `origin` without one, not from a possibly-stale local
`main`:

```bash
git fetch upstream && git checkout -b <branch_name> upstream/main --no-track
```

Preserve the user's uncommitted changes, and keep a branch that already holds
the task's work. A generated branch, such as `claude/...`, is not a task
branch, even when the session's instructions name it: create a correctly named
one and push that instead.

**Never base a branch on an unmerged PR.** A PR from a fork would then show the
other PR's commits too. If the change depends on one, say so and wait for it
to merge.

Write a commit message with the `/ddev:commit` skill, a PR with `/ddev:pr`, and
an issue with `/ddev:issue`. `.claude/settings.json` sets them up after you
trust this folder. Without them, run
`claude plugin install ddev --marketplace ddev/agent-skills`, or follow the
organization patterns linked above. Titles use
[Conventional Commits](https://www.conventionalcommits.org/):
`<type>[optional scope][optional !]: <description>[, fixes #<issue>]`.

**Pass commit messages and PR bodies through a file.** Write the text to a
file with the editor tool, then use `git commit -F <file>` or
`--body-file <file>`, never `-m` or a heredoc inside a shell string. Inside
double quotes, such as `bash -c "..."`, backticks and `$(...)` run the
command they quote. A message that quoted a token command that way once
pushed a maintainer's GitHub token. **Never run a command that prints a
credential**, such as `gh auth token` or `git credential fill`, even to check
that one exists.
