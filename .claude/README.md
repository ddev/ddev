# Claude Code configuration notes

Maintainer notes on the machinery; guidance for agents lives in `AGENTS.md`.

## Where guidance goes

| Mechanism | Loaded | Holds |
| --- | --- | --- |
| `settings.json` | Enforced by the client | Rules that must not depend on Claude choosing to follow them |
| `AGENTS.md` | Every session | Facts that apply to every change |
| `rules/*.md` | When a file matching `paths:` is read, or always without it | Guidance for one area of the tree |
| `skills/*/SKILL.md` | When invoked or judged relevant | Procedures used occasionally |

`AGENTS.md` costs context in every session, so prefer a rule or a skill unless
the guidance applies to everything, and keep it
[under 200 lines](https://code.claude.com/docs/en/memory#write-effective-instructions).

## Hooks

Hooks run in Claude's current directory, so each `make` call passes
`-C "$CLAUDE_PROJECT_DIR"`.

The formatters read the edited path from the stdin payload with `jq`, the only
place a hook is given it: `$CLAUDE_FILE_PATHS` is never populated
([anthropics/claude-code#9567](https://github.com/anthropics/claude-code/issues/9567)).
Their output goes to stderr because on a lint error make exits 2, and Claude
Code shows only stderr to Claude.

A hook's `if` takes exactly one permission rule. `Edit(...)` does not match
the Write tool, and `||` or `{a,b}` inside a rule matched nothing in testing,
so each tool and file type gets its own entry. The leading `/` anchors a
pattern to the project, so edits outside it are not formatted.

There is no commit hook. Matching `git commit` in Bash text either misses
forms like `git -C dir commit` or catches read-only commands, so `AGENTS.md`
makes `make staticrequired` a step before a commit instead.

SessionStart writes PATH to `$CLAUDE_ENV_FILE`, which Claude Code sources
before each Bash command. PATH cannot go in the `env` block, whose values are
literal: `$PATH` and `$HOME` arrive unexpanded. `make` does not depend on this
hook, since the `Makefile` prepends the dev-tools directories itself.

## Pushes

The `ask` rules make Claude prompt for every `git push`, in every permission
mode including auto and bypass. They match `git push`, `git -C <dir> push`
and `git -c <key>=<value> push`, but not a push inside a script such as
`bash -c "git push"`. So `git-hooks/pre-push` is the backstop: it refuses
pushes to `ddev/ddev` under any remote name, tag pushes, and deletions,
whatever command started the push. It allows non-fast-forward pushes, since
every remote left is a fork; the deny rules turn away `--force`, `-f` and
`+<refspec>` so that Claude uses `--force-with-lease`.

The `git -C` and `git -c` rules match "push" as a word anywhere later in the
command, so `git -C <dir> stash push` and a commit message with that word ask
for approval too.

A second SessionStart hook sets `core.hooksPath` to `.claude/git-hooks`
through `GIT_CONFIG_*` variables, so it applies only to Claude's shells and
leaves `.git/config` alone. It applies in every repository the session works
in, not only this one. So every client-side hook in `git-hooks/` passes
through to `chain`, which runs the repository's own hook of that name: from
the repository's local `core.hooksPath`, as husky or lefthook set it, or
otherwise from `.git/hooks`. The deny rules on `--no-verify` and
`core.hooksPath` keep Claude from switching the backstop off by accident;
they are not a security boundary. They also block reading or setting
`core.hooksPath` in other repositories.

The `ask` rule only helps if the person can judge the command. `AGENTS.md`
therefore asks for one plain `git push <remote> <branch>` per approval, with
remote setup and retries kept out of it. Before it, Claude names the
destination, the commits, and whether the push rewrites the branch. A guarded
one-liner such as `git remote get-url rfay || git remote add …; git push …`
hides what is about to happen, and so does a retry loop or a `bash -c`
wrapper.

The deny rules also refuse `docker push`, and `make push` and `make PUSH=true`
in `containers/`, because they publish images. A maintainer runs those in their
own terminal.

They also refuse commands that print a token, such as `gh auth token`, anywhere
in the command text. That covers a command quoted inside `bash -c "..."`, which
once put a token into a pushed commit, but also blocks a `grep` for its name.

## Scope across repositories

Settings, hooks and SessionStart variables from this file apply to the whole
session, including other repositories the session clones or works in. Only
`Edit(/...)` and `Write(/...)` patterns, rules' `paths:`, and hooks that
check their `cwd` stay inside this checkout. Keep that in mind for anything
meant only for DDEV itself:

- `suggest-make.sh` reminds Claude to use `make` when `go build` starts in this
  checkout, and never blocks it. A deny rule would block it in every
  repository. The hook's `cwd` is from before the command, so
  `cd <other repo> && go build` gets the reminder too, which does no harm.
- PATH from `.envrc` and the `env` block apply everywhere, so in another
  repository `ddev` is this checkout's build once `make` has run.

## Permissions

Every rule has a space before its `*`: `Bash(tr *)` matches only `tr`, while
`Bash(tr*)` would also match `truncate`. In a rule with an earlier `*`, the
final `*` needs an argument, so `Bash(git -C * push *)` misses a bare
`git -C <dir> push` and `Bash(git -C * push)` covers it. Fetching is allowed per
`WebFetch(domain:...)` rather than by `curl` argument patterns, which a
reordered flag or a URL in a variable defeats.

## Plugins

`extraKnownMarketplaces` declares the
[ddev/agent-skills](https://github.com/ddev/agent-skills) marketplace, and
`enabledPlugins` turns on its `ddev` plugin, which holds the
[`/ddev:` skills](https://github.com/ddev/agent-skills#skills). Both keys apply
only after someone trusts this folder. Claude Code then registers the
marketplace and shows its plugin trust warning before it installs the plugin.
Updates come from `claude plugin marketplace update ddev-agent-skills`, then
`claude plugin update ddev@ddev-agent-skills` and a new session.

## Instruction loading

A project or parent `CLAUDE.local.md` can stop Claude from loading `AGENTS.md`
under the default instruction setting. Use an `@AGENTS.md` import in a
`CLAUDE.md` or select the setting that reads both instruction files.

References: [hooks](https://code.claude.com/docs/en/hooks),
[file rules](https://code.claude.com/docs/en/permissions#read-and-edit),
[plugin marketplaces](https://code.claude.com/docs/en/plugin-marketplaces),
[instruction loading](https://code.claude.com/docs/en/memory#when-claude-code-reads-agentsmd).
