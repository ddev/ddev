# Lint and docs targets, included by the Makefile.
#
# CI skips the build and test suites when a pull request changes this file and
# nothing else they watch, so keep out anything that building or testing ddev
# uses. Variables shared with those targets stay in the Makefile.

# Required static analysis targets for pre-push.
staticrequired: setup golangci-lint gui-mod-tidy gui-lint markdownlint zensical check-image-tags

# Fail rather than skip when a required tool is absent. These targets used to
# print a note and exit 0, so `make staticrequired` reported success while
# silently running nothing -- the worst of both worlds, since it looks checked.
#
# $(2) replaces the install hint, for a tool install-dev-tools.sh does not
# carry: that script covers only the Python and Node docs tooling.
define require_tool
	@PATH="$(DEV_TOOLS_PATH):$$PATH"; command -v $(1) >/dev/null 2>&1 || { \
		echo "$(1) is required but was not found on PATH."; \
		echo "$(if $(2),$(2),Install the development tools with: scripts/install-dev-tools.sh)"; \
		$(if $(2),,echo "Expected location: $(DEV_TOOLS_DIR)";) \
		exit 1; \
	}
endef

# Check for a tool, then run it. The PATH= prefix is not redundant with the
# export at the top of the Makefile: GNU make 3.81, still /usr/bin/make on macOS,
# execs a recipe line with no shell metacharacters itself and looks the command
# up in make's own PATH rather than the exported one, so a bare
# `pyspelling --config ...` dies with "No such file or directory" even though
# the `command -v pyspelling` on the line before it just succeeded. The prefix
# forces the line through $(SHELL), which does have the exported PATH.
# $(2) must not contain commas; $(call) would split them into further
# arguments. $(3) is the optional install hint that require_tool documents.
define run_tool
	$(call require_tool,$(1),$(3))
	@PATH="$(DEV_TOOLS_PATH):$$PATH" $(1) $(2)
endef

# Best to install markdownlint-cli locally with "npm install -g markdownlint-cli"
markdownlint:
	@echo "markdownlint: "
	$(call run_tool,markdownlint,*.md docs/content 2>&1)

# DDEV_MD_FILES overrides the default *.md docs/content scope. The recipe
# reads it from the environment as a shell variable, so the shell splits it
# into file names and does not run them. Set it in the environment for
# untrusted paths: make expands a value given on its command line.
.PHONY: markdownlint-fix
markdownlint-fix:
	@echo "markdownlint --fix: "
	$(call run_tool,markdownlint,--fix $(if $(value DDEV_MD_FILES),-- $$DDEV_MD_FILES,*.md docs/content) 2>&1)

# Install zensical locally using
# https://docs.ddev.com/en/stable/developers/testing-docs/
zensical:
	@echo "zensical: "
	$(call run_tool,zensical,build --strict)

# To see what the docs will look like, you can use `make zensical-serve`
# It does require installing zensical: pip install zensical
# See https://docs.ddev.com/en/stable/developers/testing-docs/
zensical-serve:
	$(call run_tool,zensical,serve)

mkdocs: zensical
mkdocs-serve: zensical-serve

# Install linkspector locally with "sudo npm install -g @umbrelladocs/linkspector"
linkspector:
	@echo "linkspector: "
	$(call run_tool,linkspector,check)


# Best to install pyspelling locally with "sudo -H pip3 install pyspelling pymdown-extensions". Also requires aspell, `sudo apt-get install aspell"
pyspelling:
	@echo "pyspelling: "
	$(call run_tool,pyspelling,--config .spellcheck.yml)

# Install textlint locally with `npm install -g textlint textlint-filter-rule-comments textlint-rule-no-todo textlint-rule-stop-words textlint-rule-terminology`
textlint:
	@echo "textlint: "
	$(call run_tool,textlint,README.md docs/**)

# golangci-lint is a Go binary, so it comes from neither install-dev-tools.sh
# nor DEV_TOOLS_DIR. A variable because both targets below need it.
GOLANGCI_LINT_HINT = Install golangci-lint from https://golangci-lint.run/docs/welcome/install/local/

golangci-lint:
	@echo "golangci-lint: "
	$(call run_tool,golangci-lint,run $(SRC_AND_UNDER),$(GOLANGCI_LINT_HINT))

# gui/ is a separate module, unvendored and independent of this one.
# This tidies it and fails until the result is staged for commit, as CI's
# Static Validation does.
.PHONY: gui-mod-tidy
gui-mod-tidy:
	@echo "gui-mod-tidy: "
	@cd gui && go mod tidy
	@git diff --quiet -- gui/go.mod gui/go.sum || { echo "gui/go.mod or go.sum changed after 'go mod tidy'; stage and commit them."; exit 1; }

# gui/ is a separate, unvendored module, so it downloads its modules.
# Lint it as Windows code, which needs no CGO or GTK headers. CI also lints
# it for Linux and macOS.
.PHONY: gui-lint
gui-lint:
	@echo "gui-lint: "
	$(call require_tool,golangci-lint,$(GOLANGCI_LINT_HINT))
	@cd gui && GOOS=windows PATH="$(DEV_TOOLS_PATH):$$PATH" golangci-lint run --modules-download-mode=mod $(GUI_LINT_ARGS) ./...

# `run --fix` applies the gofmt formatter too, so there is no gofmt target.
# DDEV_GO_FILES overrides the default $(SRC_AND_UNDER) scope; a path in
# gui/ is fixed in that module instead. The recipe reads it from the
# environment as a shell variable, so the shell splits it into file names
# and does not run them. Set it in the environment for untrusted paths:
# make expands a value given on its command line.
.PHONY: golangci-lint-fix
golangci-lint-fix:
	@echo "golangci-lint --fix: "
ifneq ($(filter gui% $(CURDIR)/gui%,$(value DDEV_GO_FILES)),)
	@$(MAKE) --no-print-directory gui-lint GUI_LINT_ARGS=--fix
else
	$(call run_tool,golangci-lint,run --fix $(if $(value DDEV_GO_FILES),-- $$DDEV_GO_FILES,$(SRC_AND_UNDER)),$(GOLANGCI_LINT_HINT))
endif
