---
paths:
  - "docs/**"
  - "**/*.md"
---

# Documentation and Markdown

## Checks

CI's `docs-check.yml` also runs these three, and none of them run as part of
`make staticrequired`:

```bash
make textlint     # Terminology and stop words, per .textlintrc; README.md and docs/ only
make pyspelling   # Spellcheck, per .spellcheck.yml
make linkspector  # External link check
```

Before committing a change in `docs/`, run `make staticrequired`,
`make textlint` and `make pyspelling`, which takes about 30 seconds. Add a
correct word that the spellcheck rejects to `.spellcheckwordlist.txt`. Leave
`make linkspector` to CI, unless you are debugging a hit it raised.

`.textlintrc` enforces DDEV's spellings: `DDEV` rather than `ddev` in prose,
`VS Code`, `HTTP`, `HTTPS`, and `web server` as two words. The lowercase `ddev`
is correct in a command or code span, where the linter does not look.

## Line wrapping: committed files versus GitHub bodies

Committed Markdown — this file, `AGENTS.md`, everything under `docs/` — allows
hand-wrapped prose: a lone newline in an ordinary paragraph renders as
whitespace. Docs use Zensical's Python-Markdown extensions; preserve their
admonition, tab, and list syntax, including four-space list indentation.

Issue, PR, and comment **bodies** invert that rule: GitHub shows each line
break inside a paragraph as `<br>`, so write each paragraph on one line.
