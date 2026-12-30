---
paths:
  - "docs/**"
  - "**/*.md"
---

# Documentation and Markdown

## Checks

`AGENTS.md` says which checks to run before a commit. Add a correct word that
the spellcheck rejects to `.spellcheckwordlist.txt`. Leave `make linkspector`
to CI, unless you are debugging a hit it raised.

## Line wrapping: committed files versus GitHub bodies

Committed Markdown — this file, `AGENTS.md`, everything under `docs/` — allows
hand-wrapped prose: a lone newline in an ordinary paragraph renders as
whitespace. Docs use Zensical's Python-Markdown extensions; preserve their
admonition, tab, and list syntax, including four-space list indentation.

Issue, PR, and comment **bodies** invert that rule: GitHub shows each line
break inside a paragraph as `<br>`, so write each paragraph on one line.
