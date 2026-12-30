---
paths:
  - "containers/**"
  - "pkg/versionconstants/**"
---

# Image tags

The image tags in `pkg/versionconstants/` are generated; never hand-edit them.
`make` rebuilds any image whose content changed and rewrites its tag.
`make retag-images` rewrites the tag without building. Commit the new tag with
the `containers/` change, or `make staticrequired` fails.
