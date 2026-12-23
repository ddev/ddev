# Makefile for a standard golang repo with associated container

# scripts/install-dev-tools.sh puts the docs tooling in its own venv and npm
# prefix, and until now only .envrc added those to PATH. direnv covers
# interactive shells that have it hooked in and nothing else, so a make target
# could resolve some other copy of a tool instead: a Homebrew pyspelling, for
# instance, whose Python prefix has no pymdown-extensions and so cannot read
# .spellcheck.yml at all. Prepend the dev-tools directories here so make always
# gets the ones we installed. Missing directories on PATH are harmless.
DEV_TOOLS_DIR ?= $(HOME)/.ddev-dev-tools
DEV_TOOLS_PATH = $(DEV_TOOLS_DIR)/python/bin:$(DEV_TOOLS_DIR)/node/bin
ifeq ($(OS),Windows_NT)
# Native Windows make sees PATH as C:\...;C:\..., so joining with colons yields
# garbage. Venvs use Scripts and npm has no bin there; the shell adds them in
# require_tool, where $$PATH is already in its own format. EXTRA_PATH
# rides along in DEV_TOOLS_PATH because the export below is skipped.
DEV_TOOLS_DIR := $(shell cygpath -u '$(DEV_TOOLS_DIR)')
DEV_TOOLS_PATH = $(DEV_TOOLS_DIR)/python/Scripts:$(DEV_TOOLS_DIR)/node$(if $(EXTRA_PATH),:$(EXTRA_PATH))
else
export PATH := $(DEV_TOOLS_PATH):$(EXTRA_PATH):$(PATH)
endif

BUILD_BASE_DIR ?= $(PWD)

GOTMP=.gotmp
SHELL = /bin/bash
PWD = $(shell pwd)
GORACE = "halt_on_error=1"
CGO_ENABLED = 0
SIGNING_TOOLS_REVISION ?= main
SIGNING_TOOLS_RAW_URL = https://raw.githubusercontent.com/ddev/signing_tools/$(SIGNING_TOOLS_REVISION)
DDEV_MACOS_CERT_FILE ?=
DDEV_MACOS_CERT_NAME ?= Developer ID Application: DDEV Foundation (9HQ298V2BW)
DDEV_MACOS_APPLE_ID ?= notarizer@ddev.com
DDEV_MACOS_TEAM_ID ?= 9HQ298V2BW
.PHONY: darwin_amd64 darwin_arm64 darwin_amd64_notarized darwin_arm64_notarized darwin_arm64_signed darwin_amd64_signed linux_amd64 linux_arm64 linux_arm windows_amd64 windows_arm64 windows_amd64_binaries windows_arm64_binaries windows_binaries windows_sign_binaries windows_install setup

# Expands SRC_DIRS into the common golang ./dir/... format for "all below"
SRC_AND_UNDER = $(patsubst %,./%/...,$(SRC_DIRS))

TESTTMP=/tmp/testresults

# This repo's root import path (under GOPATH).
PKG := github.com/ddev/ddev

# Top-level directories to build
SRC_DIRS := cmd pkg

# Version variables to replace in build
VERSION_VARIABLES ?= DdevVersion AmplitudeAPIKey BuildSource

# These variables will be used as the default unless overridden by the make
DdevVersion ?= $(VERSION)

# VERSION can be set by
  # Default: git tag
  # make command line: make VERSION=0.9.0
# It can also be explicitly set in the Makefile as commented out below.

# This version-strategy uses git tags to set the version string
# VERSION can be overridden on make commandline: make VERSION=0.9.1 push
# A tag build in GitHub Actions uses the tag that triggered it: with several
# tags on one commit, such as v1.25.4-rc1 and v1.25.4, `git describe` can
# pick the prerelease tag.
VERSION := $(if $(filter tag,$(GITHUB_REF_TYPE)),$(GITHUB_REF_NAME),$(shell git describe --tags --always --dirty))

# BuildSource ties an unreleased `ddev version` build back to where it came
# from: a GitHub Actions run when the GITHUB_* variables Actions sets are
# present, otherwise the builder and branch of a local `make` build. Written
# as a standalone script rather than inline shell: $(shell ...) balances every
# parenthesis in its argument, including literal ones meant for the shell, so
# anything more than a one-liner belongs in its own file.
BuildSource := $(shell ./scripts/build-source.sh "$(VERSION)")
# Some things insist on having the version without the leading 'v', so provide a
# $(NO_V_VERSION) without it.
# no_v_version removes the front v, for Chocolatey mostly
NO_V_VERSION=$(shell echo $(VERSION) | awk -F"-" '{ OFS="-"; sub(/^./, "", $$1); printf $$0; }')
GITHUB_ORG := ddev
# DDEV's fork of FiloSottile/mkcert, compatible with it.
MKCERT_REPO := ddev/mkcert
MKCERT_VERSION := $(shell sed -n 's/^ARG MKCERT_VERSION=//p' containers/ddev-webserver/Dockerfile)
MKCERT_DOWNLOAD_URL := https://github.com/$(MKCERT_REPO)/releases/download/$(MKCERT_VERSION)

BUILD_OS = $(shell go env GOHOSTOS)
BUILD_ARCH = $(shell go env GOHOSTARCH)
VERSION_LDFLAGS=$(foreach v,$(VERSION_VARIABLES),-X '$(PKG)/pkg/versionconstants.$(v)=$($(v))')
# Static link, version variables, strip symbols and dwarf info
LDFLAGS=-extldflags -static $(VERSION_LDFLAGS) -s -w
DEFAULT_BUILD=$(shell go env GOHOSTOS)_$(shell go env GOHOSTARCH)

build: autotag-images $(DEFAULT_BUILD)

# autotag-images detects, per container image, whether the image's own content
# (see containers/hash-paths.sh) has changed since the tag committed in
# pkg/versionconstants/versionconstants.go. Unchanged images are a fast no-op
# (no Docker, no network). A changed image is built locally (host arch only)
# and its tag in versionconstants.go is rewritten automatically - see
# containers/autotag.sh and docs/content/developers/building-contributing.md.
# Only the default db variant (mariadb_11.8) is built here, to keep an
# unrelated rebuild cheap. Every ddev-dbserver variant shares BaseDBTag, so a
# dbserver change moves the tag for all of them at once; CI builds and pushes
# the whole matrix (containers/ddev-dbserver/variants.txt), and the rest are
# pulled from the registry.
.PHONY: autotag-images
autotag-images:
	@containers/autotag.sh WebTag ddev/ddev-webserver containers/ddev-webserver containers/containers_shared.mk -- $(MAKE) -C containers/ddev-webserver images
	@containers/autotag.sh TraefikRouterTag ddev/ddev-traefik-router containers/ddev-traefik-router containers/containers_shared.mk -- $(MAKE) -C containers/ddev-traefik-router container
	@containers/autotag.sh SSHAuthTag ddev/ddev-ssh-agent containers/ddev-ssh-agent containers/containers_shared.mk -- $(MAKE) -C containers/ddev-ssh-agent container
	@containers/autotag.sh XhguiTag ddev/ddev-xhgui containers/ddev-xhgui containers/containers_shared.mk -- $(MAKE) -C containers/ddev-xhgui container
	@containers/autotag.sh BaseDBTag ddev/ddev-dbserver-mariadb-11.8 containers/ddev-dbserver containers/get_arch.sh -- $(MAKE) -C containers/ddev-dbserver mariadb_11.8_$(shell go env GOHOSTARCH)

# retag-images is autotag-images without the Docker half: it rewrites the
# changed images' tags in versionconstants.go and leaves the building to CI.
# The tags it writes name images that exist nowhere until that push completes.
.PHONY: retag-images
retag-images:
	@containers/retag-images.sh

# release-prep stamps a release marker into every image's Dockerfile so all of
# their hashes move, then retags as above, so the pull request rebuilds and
# retests every image. `make release-prep TAG=v1.25.4`, or bare to be asked.
.PHONY: release-prep
release-prep:
	@containers/release-prep.sh $(TAG)

# print-image-tags prints the tag each image would use right now (computed,
# not necessarily built or pushed) - use this to find the value to pass to
# the push-tagged-image.yml / push-tagged-dbimage.yml tag input.
.PHONY: print-image-tags
print-image-tags:
	@echo "WebTag:            $$(containers/autotag.sh --print-only WebTag ddev/ddev-webserver containers/ddev-webserver containers/containers_shared.mk)"
	@echo "TraefikRouterTag:  $$(containers/autotag.sh --print-only TraefikRouterTag ddev/ddev-traefik-router containers/ddev-traefik-router containers/containers_shared.mk)"
	@echo "SSHAuthTag:        $$(containers/autotag.sh --print-only SSHAuthTag ddev/ddev-ssh-agent containers/ddev-ssh-agent containers/containers_shared.mk)"
	@echo "XhguiTag:          $$(containers/autotag.sh --print-only XhguiTag ddev/ddev-xhgui containers/ddev-xhgui containers/containers_shared.mk)"
	@echo "BaseDBTag:         $$(containers/autotag.sh --print-only BaseDBTag ddev/ddev-dbserver-mariadb-11.8 containers/ddev-dbserver containers/get_arch.sh)"


# Provide shorthand targets
linux_amd64: $(GOTMP)/bin/linux_amd64/ddev $(GOTMP)/bin/linux_amd64/ddev-hostname
linux_arm64: $(GOTMP)/bin/linux_arm64/ddev $(GOTMP)/bin/linux_arm64/ddev-hostname
darwin_amd64: $(GOTMP)/bin/darwin_amd64/ddev $(GOTMP)/bin/darwin_amd64/ddev-hostname
darwin_arm64: $(GOTMP)/bin/darwin_arm64/ddev $(GOTMP)/bin/darwin_arm64/ddev-hostname
windows_amd64: windows_amd64_install
windows_arm64: windows_arm64_install
wsl_amd64: $(GOTMP)/bin/wsl_amd64/ddev-hostname.exe $(GOTMP)/bin/wsl_amd64/mkcert.exe
wsl_arm64: $(GOTMP)/bin/wsl_arm64/ddev-hostname.exe $(GOTMP)/bin/wsl_arm64/mkcert.exe

completions: $(GOTMP)/bin/completions.tar.gz

TARGETS=$(GOTMP)/bin/linux_amd64/ddev $(GOTMP)/bin/linux_arm64/ddev $(GOTMP)/bin/linux_arm/ddev $(GOTMP)/bin/darwin_amd64/ddev $(GOTMP)/bin/darwin_arm64/ddev $(GOTMP)/bin/windows_amd64/ddev.exe $(GOTMP)/bin/windows_arm64/ddev.exe $(GOTMP)/bin/linux_amd64/ddev-hostname $(GOTMP)/bin/linux_arm64/ddev-hostname $(GOTMP)/bin/darwin_amd64/ddev-hostname $(GOTMP)/bin/darwin_arm64/ddev-hostname $(GOTMP)/bin/windows_amd64/ddev-hostname.exe $(GOTMP)/bin/windows_arm64/ddev-hostname.exe
# Always hand the build to go, whose cache decides what changed. Make's own
# timestamps miss //go:embed assets and the git-derived VERSION in LDFLAGS.
.PHONY: FORCE
FORCE:
$(TARGETS): FORCE
	@rm -f $@
	@export TARGET=$(word 3, $(subst /, ,$@)); \
	if [[ "$@" == *ddev-hostname.exe ]]; then \
		export BUILDARGS="" CGO_ENABLED=0 GORACE=""; \
	else \
		export CGO_ENABLED="$(CGO_ENABLED)" GORACE="$(GORACE)" BUILDARGS="$(BUILDARGS)" ; \
	fi; \
	echo "building $@ from $(SRC_AND_UNDER) GORACE=$$GORACE CGO_ENABLED=$$CGO_ENABLED BUILDARGS=$$BUILDARGS"; \
	export GOOS="$${TARGET%_*}" GOARCH="$${TARGET#*_}" GOPATH="$(PWD)/$(GOTMP)" GOCACHE="$(PWD)/$(GOTMP)/.cache"; \
	mkdir -p $(GOTMP)/{.cache,pkg,src,bin/$$TARGET}; \
	chmod 777 $(GOTMP)/{.cache,pkg,src,bin/$$TARGET}; \
	go build -trimpath -o $(GOTMP)/bin/$$TARGET -installsuffix static $$BUILDARGS -ldflags " $(LDFLAGS) " $(SRC_AND_UNDER)
	$(shell if [ -d $(GOTMP) ]; then chmod -R u+w $(GOTMP); fi)
	@echo $(VERSION) >VERSION.txt


$(GOTMP)/bin/completions.tar.gz: $(DEFAULT_BUILD)
	$(GOTMP)/bin/$(BUILD_OS)_$(BUILD_ARCH)/ddev_gen_autocomplete
	tar -C $(GOTMP)/bin/completions -czf $(GOTMP)/bin/completions.tar.gz .

# WSL2 build targets - copy Windows binaries to Linux-style directories for packaging
$(GOTMP)/bin/wsl_amd64/ddev-hostname.exe: $(GOTMP)/bin/windows_amd64/ddev-hostname.exe
	mkdir -p $(GOTMP)/bin/wsl_amd64
	cp $< $@

$(GOTMP)/bin/wsl_arm64/ddev-hostname.exe: $(GOTMP)/bin/windows_arm64/ddev-hostname.exe
	mkdir -p $(GOTMP)/bin/wsl_arm64
	cp $< $@

$(GOTMP)/bin/wsl_amd64/mkcert.exe: $(GOTMP)/bin/windows_amd64/mkcert.exe
	mkdir -p $(GOTMP)/bin/wsl_amd64
	cp $< $@

$(GOTMP)/bin/wsl_arm64/mkcert.exe: $(GOTMP)/bin/windows_arm64/mkcert.exe
	mkdir -p $(GOTMP)/bin/wsl_arm64
	cp $< $@

mkcert: $(GOTMP)/bin/darwin_arm64/mkcert $(GOTMP)/bin/darwin_amd64/mkcert $(GOTMP)/bin/linux_arm64/mkcert $(GOTMP)/bin/linux_amd64/mkcert

# Set CURL to the Homebrew-installed curl, fallback to default
CURL := $(shell command -v /opt/homebrew/opt/curl/bin/curl || command -v /usr/local/opt/curl/bin/curl || echo curl)
# No --retry-delay, so curl backs off exponentially and rides out GitHub
# release-asset outages longer than a fixed delay would.
DOWNLOAD_RETRY := --retry 8 --retry-max-time 300 --retry-connrefused --retry-all-errors

MKCERT_SUMS := $(GOTMP)/mkcert-$(MKCERT_VERSION).SHA256SUMS
$(MKCERT_SUMS):
	@mkdir -p $(GOTMP)
	$(CURL) --fail -sSL $(DOWNLOAD_RETRY) -o $@ "$(MKCERT_DOWNLOAD_URL)/SHA256SUMS"

# check_mkcert_sum,<downloaded file>,<release asset name> removes the file and
# fails unless its SHA-256 matches the release's SHA256SUMS.
check_mkcert_sum = expected=$$(awk -v f="$(2)" '$$2 == f { print $$1 }' $(MKCERT_SUMS)) && \
	actual=$$($(SHASUM) "$(1)" | cut -d' ' -f1) && \
	if [ -z "$$expected" ] || [ "$$expected" != "$$actual" ]; then \
		echo "$(1): SHA-256 $$actual doesn't match $(2) in $(MKCERT_SUMS)" >&2; rm -f "$(1)"; exit 1; \
	fi

# mkcert is only needed to package releases, not to build or test ddev.
$(GOTMP)/bin/darwin_arm64/mkcert $(GOTMP)/bin/darwin_amd64/mkcert $(GOTMP)/bin/linux_arm64/mkcert $(GOTMP)/bin/linux_amd64/mkcert: $(MKCERT_SUMS)
	@export TARGET=$(word 3, $(subst /, ,$@)) && \
	export GOOS="$${TARGET%_*}" GOARCH="$${TARGET#*_}" && \
	mkdir -p $(GOTMP)/bin/$${GOOS}_$${GOARCH} && \
	$(CURL) --fail -JL -s -S $(DOWNLOAD_RETRY) -o $@ "$(MKCERT_DOWNLOAD_URL)/mkcert-$(MKCERT_VERSION)-$${GOOS}-$${GOARCH}" && \
	$(call check_mkcert_sum,$@,mkcert-$(MKCERT_VERSION)-$${GOOS}-$${GOARCH}) && \
	chmod +x $@

TEST_TIMEOUT ?= 6h
BUILD_ARCH = $(shell go env GOARCH)

DDEVNAME=ddev
SHASUM=shasum -a 256
ifeq ($(BUILD_OS),windows)
	DDEVNAME=ddev.exe
	SHASUM=sha256sum
endif

DDEV_PATH=$(PWD)/$(GOTMP)/bin/$(BUILD_OS)_$(BUILD_ARCH)
DDEV_BINARY_FULLPATH=$(DDEV_PATH)/$(DDEVNAME)

# If DDEV_EMBARGO_TESTS is set, pass it to go test as -skip. First turn CR and
# LF into "|", then remove empty values and spaces around "|", because an empty
# value like the end of "A|" would make -skip skip every test.
EMBARGO_TESTS := $(shell printf '%s' "$$DDEV_EMBARGO_TESTS" | tr '\r\n' '||' | sed 's/[ |]*|[ |]*/|/g;s/^[ |]*//;s/[ |]*$$//')
EMBARGO_SKIP_FLAG := $(if $(EMBARGO_TESTS),-skip "$(EMBARGO_TESTS)",)

# When GOTESTSUM_JSONFILE_DIR is set, tests run through gotestsum instead of
# `go test` directly, additionally writing structured per-test JSON events to
# <dir>/<name>.ndjson for the CI test-runtime collector (see
# perf/collector/README.md). --format=standard-verbose mirrors plain
# `go test -v` console output, including full failure detail, so CI log
# review is unaffected. Unset by default, so local `make test` needs no
# gotestsum install and behaves exactly as before.
GOTESTSUM_JSONFILE_DIR ?=
gotest = $(if $(GOTESTSUM_JSONFILE_DIR),gotestsum --format=standard-verbose --jsonfile=$(GOTESTSUM_JSONFILE_DIR)/$(1).ndjson --,go test)

# Override test section with tests specific to ddev
test: testpkg testcmd

testcmd: $(DEFAULT_BUILD) setup
	@echo LDFLAGS=$(LDFLAGS)
	@echo DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH)
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); $(call gotest,testcmd) $(USEMODVENDOR) -p 1 -timeout $(TEST_TIMEOUT) -v -installsuffix static -ldflags " $(LDFLAGS) " ./cmd/... $(EMBARGO_SKIP_FLAG) $(TESTARGS)

testpkg: testnotddevapp testddevapp

testddevapp: $(DEFAULT_BUILD) setup
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); $(call gotest,testddevapp) $(USEMODVENDOR) -p 1 -timeout $(TEST_TIMEOUT) -v -installsuffix static -ldflags " $(LDFLAGS) " ./pkg/ddevapp $(EMBARGO_SKIP_FLAG) $(TESTARGS)

testnotddevapp: $(DEFAULT_BUILD) setup
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); $(call gotest,testnotddevapp) $(USEMODVENDOR) -p 1 -timeout $(TEST_TIMEOUT) -v -installsuffix static -ldflags " $(LDFLAGS) " $(shell go list ./pkg/... | grep -v '/pkg/ddevapp$$') $(EMBARGO_SKIP_FLAG) $(TESTARGS)

testfullsitesetup: $(DEFAULT_BUILD) setup
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); go test $(USEMODVENDOR) -p 1 -timeout $(TEST_TIMEOUT) -v -installsuffix static -ldflags " $(LDFLAGS) " ./pkg/ddevapp -run TestDdevFullSiteSetup $(EMBARGO_SKIP_FLAG) $(TESTARGS)

testonepkg: $(DEFAULT_BUILD) setup
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	@if [ -z "$(TESTPKG)" ]; then echo "ERROR: TESTPKG must be set, e.g., make testonepkg TESTPKG=./pkg/util"; exit 1; fi
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); go test $(USEMODVENDOR) -p 1 -timeout $(TEST_TIMEOUT) -v -installsuffix static -ldflags " $(LDFLAGS) " $(TESTPKG) $(EMBARGO_SKIP_FLAG) $(TESTARGS)

# testonefile runs all tests found in a single _test.go file.
# Usage: make testonefile TESTFILE=./pkg/ddevapp/ddevapp_test.go [TESTARGS="-count=1"]
testonefile: $(DEFAULT_BUILD) setup
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	@if [ -z "$(TESTFILE)" ]; then echo "ERROR: TESTFILE must be set, e.g., make testonefile TESTFILE=./pkg/util/utils_test.go"; exit 1; fi
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); go test $(USEMODVENDOR) -p 1 -timeout $(TEST_TIMEOUT) -v -installsuffix static -ldflags " $(LDFLAGS) " $(shell dirname "$(TESTFILE)") -run "$(shell grep -oE '^func Test[[:alnum:]_]+' "$(TESTFILE)" | sed 's/^func //' | tr '\n' '|' | sed 's/|$$//')" $(EMBARGO_SKIP_FLAG) $(TESTARGS)

testwininstaller: windows_amd64_install
	@echo "Running Windows installer tests..."
	export DDEV_TEST_USE_REAL_INSTALLER=true; go test -p 1 -timeout 15m -v ./winpkg -run TestWindowsInstaller $(EMBARGO_SKIP_FLAG) $(TESTARGS)

# testwsl2scripts tests the manual WSL2 install PowerShell scripts. Unlike
# testwininstaller it does not build the installer .exe (the scripts install
# ddev from the apt repo and use mkcert.exe from PATH).
testwsl2scripts:
	@echo "Running WSL2 install-script tests..."
	export DDEV_TEST_USE_REAL_INSTALLER=true; go test -p 1 -timeout 15m -v ./winpkg -run TestWSL2InstallScripts $(EMBARGO_SKIP_FLAG) $(TESTARGS)

setup:
	@mkdir -p $(GOTMP)/{bin/linux_arm64,bin/linux_amd64,bin/darwin_arm64,bin/darwin_amd64,bin/windows_amd64,bin/windows_arm64,src,pkg/mod/cache,.cache}
	@mkdir -p $(TESTTMP)
	@if [ -n "$(GOTESTSUM_JSONFILE_DIR)" ]; then mkdir -p "$(GOTESTSUM_JSONFILE_DIR)"; fi

# Required static analysis targets for pre-push.
staticrequired: setup golangci-lint gui-mod-tidy gui-lint markdownlint zensical check-image-tags

# A changed image whose tag never made it into versionconstants.go ships a
# binary pulling tags nothing builds. Checked rather than fixed here, because
# fixing means a Docker build - run `make` for that.
.PHONY: check-image-tags
check-image-tags:
	@containers/check-image-tags.sh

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
# export at the top of this file: GNU make 3.81, still /usr/bin/make on macOS,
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

darwin_amd64_signed: $(GOTMP)/bin/darwin_amd64/ddev $(GOTMP)/bin/darwin_amd64/ddev-hostname
	@if [ -z "$(DDEV_MACOS_SIGNING_PASSWORD)" ] || [ -z "$(DDEV_MACOS_CERT_FILE)" ]; then \
		echo "Skipping signing ddev for macOS; DDEV_MACOS_SIGNING_PASSWORD and DDEV_MACOS_CERT_FILE are required"; \
	else \
		for bin in $^; do \
			set -o errexit -o pipefail; \
			codesign --remove-signature "$$bin" || true; \
			$(CURL) -s --retry 5 --retry-delay 5 --retry-connrefused --retry-all-errors $(SIGNING_TOOLS_RAW_URL)/macos_sign.sh | \
				bash -s - --signing-password="$(DDEV_MACOS_SIGNING_PASSWORD)" --cert-file="$(DDEV_MACOS_CERT_FILE)" --cert-name="$(DDEV_MACOS_CERT_NAME)" --target-binary="$$bin"; \
		done; \
	fi
darwin_arm64_signed: $(GOTMP)/bin/darwin_arm64/ddev $(GOTMP)/bin/darwin_arm64/ddev-hostname
	@if [ -z "$(DDEV_MACOS_SIGNING_PASSWORD)" ] || [ -z "$(DDEV_MACOS_CERT_FILE)" ]; then \
		echo "Skipping signing ddev for macOS; DDEV_MACOS_SIGNING_PASSWORD and DDEV_MACOS_CERT_FILE are required"; \
	else \
		for bin in $^; do \
			set -o errexit -o pipefail; \
			codesign --remove-signature "$$bin" || true; \
			$(CURL) -s --retry 5 --retry-delay 5 --retry-connrefused --retry-all-errors $(SIGNING_TOOLS_RAW_URL)/macos_sign.sh | \
				bash -s - --signing-password="$(DDEV_MACOS_SIGNING_PASSWORD)" --cert-file="$(DDEV_MACOS_CERT_FILE)" --cert-name="$(DDEV_MACOS_CERT_NAME)" --target-binary="$$bin"; \
		done; \
	fi
darwin_amd64_notarized: darwin_amd64_signed
	@if [ -z "$(DDEV_MACOS_APP_PASSWORD)" ] || [ -z "$(DDEV_MACOS_SIGNING_PASSWORD)" ] || [ -z "$(DDEV_MACOS_CERT_FILE)" ]; then echo "Skipping notarizing ddev for macOS; DDEV_MACOS_APP_PASSWORD, DDEV_MACOS_SIGNING_PASSWORD, and DDEV_MACOS_CERT_FILE are required"; else \
		set -o errexit -o pipefail; \
		echo "Notarizing $(GOTMP)/bin/darwin_amd64/ddev and ddev-hostname ..." ; \
		$(CURL) -sSL --retry 5 --retry-delay 5 --retry-connrefused --retry-all-errors -f $(SIGNING_TOOLS_RAW_URL)/macos_notarize.sh | bash -s -  --app-specific-password=$(DDEV_MACOS_APP_PASSWORD) --apple-id=$(DDEV_MACOS_APPLE_ID) --team-id=$(DDEV_MACOS_TEAM_ID) --primary-bundle-id=com.ddev.ddev --target-binary="$(GOTMP)/bin/darwin_amd64/ddev" ; \
		$(CURL) -sSL --retry 5 --retry-delay 5 --retry-connrefused --retry-all-errors -f $(SIGNING_TOOLS_RAW_URL)/macos_notarize.sh | bash -s -  --app-specific-password=$(DDEV_MACOS_APP_PASSWORD) --apple-id=$(DDEV_MACOS_APPLE_ID) --team-id=$(DDEV_MACOS_TEAM_ID) --primary-bundle-id=com.ddev.ddev --target-binary="$(GOTMP)/bin/darwin_amd64/ddev-hostname" ; \
	fi
darwin_arm64_notarized: darwin_arm64_signed
	@if [ -z "$(DDEV_MACOS_APP_PASSWORD)" ] || [ -z "$(DDEV_MACOS_SIGNING_PASSWORD)" ] || [ -z "$(DDEV_MACOS_CERT_FILE)" ]; then echo "Skipping notarizing ddev for macOS; DDEV_MACOS_APP_PASSWORD, DDEV_MACOS_SIGNING_PASSWORD, and DDEV_MACOS_CERT_FILE are required"; else \
		set -o errexit -o pipefail; \
		echo "Notarizing $(GOTMP)/bin/darwin_arm64/ddev and ddev-hostname ..." ; \
		$(CURL) -sSL --retry 5 --retry-delay 5 --retry-connrefused --retry-all-errors -f $(SIGNING_TOOLS_RAW_URL)/macos_notarize.sh | bash -s - --app-specific-password=$(DDEV_MACOS_APP_PASSWORD) --apple-id=$(DDEV_MACOS_APPLE_ID) --team-id=$(DDEV_MACOS_TEAM_ID) --primary-bundle-id=com.ddev.ddev --target-binary="$(GOTMP)/bin/darwin_arm64/ddev" ; \
		$(CURL) -sSL --retry 5 --retry-delay 5 --retry-connrefused --retry-all-errors -f $(SIGNING_TOOLS_RAW_URL)/macos_notarize.sh | bash -s - --app-specific-password=$(DDEV_MACOS_APP_PASSWORD) --apple-id=$(DDEV_MACOS_APPLE_ID) --team-id=$(DDEV_MACOS_TEAM_ID) --primary-bundle-id=com.ddev.ddev --target-binary="$(GOTMP)/bin/darwin_arm64/ddev-hostname" ; \
	fi

windows_amd64_install: $(GOTMP)/bin/windows_amd64/ddev_windows_amd64_installer.exe
windows_arm64_install: $(GOTMP)/bin/windows_arm64/ddev_windows_arm64_installer.exe
windows_install: windows_amd64_install windows_arm64_install

# A Windows release is assembled in three phases because signtool runs only on
# the signing host, while everything else cross-builds on Linux: the binaries
# are built and signed, NSIS packs the signed binaries into an installer, and
# the installer is then signed itself. The signing and packaging targets take
# no build prerequisites, so main-build.yml can run one on a machine holding
# nothing but signtool and the files it downloaded.
windows_amd64_binaries: $(GOTMP)/bin/windows_amd64/ddev.exe $(GOTMP)/bin/windows_amd64/ddev-hostname.exe $(GOTMP)/bin/windows_amd64/mkcert.exe $(GOTMP)/bin/windows_amd64/mkcert_license.txt windows_amd64_gui
windows_arm64_binaries: $(GOTMP)/bin/windows_arm64/ddev.exe $(GOTMP)/bin/windows_arm64/ddev-hostname.exe $(GOTMP)/bin/windows_arm64/mkcert.exe $(GOTMP)/bin/windows_arm64/mkcert_license.txt windows_arm64_gui
windows_binaries: windows_amd64_binaries windows_arm64_binaries

# The GUI app (gui/) needs no CGO on Windows, so it cross-builds here
# and ships in the installer next to ddev.exe. Its module has its own
# dependencies, so Go rebuilds it only when something changed.
windows_%_gui:
	$(MAKE) -C gui GOOS=windows GOARCH=$* VERSION=$(VERSION) binary

# An RFC 3161 timestamp keeps the signature valid after the certificate expires.
SIGNTOOL_TSA ?= http://timestamp.digicert.com

windows_%_sign_binaries:
	@if [ "$(DDEV_WINDOWS_SIGN)" != "true" ] ; then echo "Skipping signing $* binaries, DDEV_WINDOWS_SIGN not set"; else \
		echo "Signing windows $* binaries..." && \
		signtool sign -fd SHA256 -tr "$(SIGNTOOL_TSA)" -td SHA256 "$(GOTMP)/bin/windows_$*/ddev.exe" "$(GOTMP)/bin/windows_$*/ddev-hostname.exe" "$(GOTMP)/bin/windows_$*/mkcert.exe" "$(GOTMP)/bin/windows_$*/ddev_gen_autocomplete.exe" "$(GOTMP)/bin/windows_$*/ddev-gui.exe"; \
	fi

windows_sign_binaries: windows_amd64_sign_binaries windows_arm64_sign_binaries

# Packs whatever is already in $(GOTMP)/bin/windows_$* and $(GOTMP)/bin/linux_$*.
# makensis aborts with std::bad_alloc under the C locale or none, as in a
# minimal environment, so it gets a UTF-8 one.
windows_%_package:
	@LC_ALL=C.UTF-8 makensis -DTARGET_ARCH=$* -DVERSION=$(VERSION) winpkg/ddev_windows_installer.nsi  # brew install makensis, apt-get install nsis, or install on Windows

windows_%_sign_installer:
	@if [ "$(DDEV_WINDOWS_SIGN)" != "true" ] ; then echo "Skipping signing $* installer, DDEV_WINDOWS_SIGN not set"; else \
		echo "Signing windows $* installer..." && \
		signtool sign -fd SHA256 -tr "$(SIGNTOOL_TSA)" -td SHA256 "$(GOTMP)/bin/windows_$*/ddev_windows_$*_installer.exe"; \
	fi
	$(MAKE) windows_$*_installer_checksum

# Separate from signing because signing rewrites the installer, so whichever
# machine signs last has to be the one that hashes it.
windows_%_installer_checksum:
	$(SHASUM) $(GOTMP)/bin/windows_$*/ddev_windows_$*_installer.exe >$(GOTMP)/bin/windows_$*/ddev_windows_$*_installer.exe.sha256.txt

# The wsl_amd64/wsl_arm64 targets above rebuild the Windows binaries first,
# discarding any signature applied elsewhere. This copies what is already there.
wsl_%_copy:
	mkdir -p $(GOTMP)/bin/wsl_$*
	cp $(GOTMP)/bin/windows_$*/ddev-hostname.exe $(GOTMP)/bin/windows_$*/mkcert.exe $(GOTMP)/bin/wsl_$*/

$(GOTMP)/bin/windows_amd64/ddev_windows_amd64_installer.exe: windows_amd64_binaries linux_amd64 $(GOTMP)/bin/linux_amd64/mkcert winpkg/ddev_windows_installer.nsi
	$(MAKE) windows_amd64_sign_binaries
	$(MAKE) windows_amd64_package
	$(MAKE) windows_amd64_sign_installer

$(GOTMP)/bin/windows_arm64/ddev_windows_arm64_installer.exe: windows_arm64_binaries linux_arm64 $(GOTMP)/bin/linux_arm64/mkcert winpkg/ddev_windows_installer.nsi
	$(MAKE) windows_arm64_sign_binaries
	$(MAKE) windows_arm64_package
	$(MAKE) windows_arm64_sign_installer

no_v_version:
	@echo $(NO_V_VERSION)

# Packages the installer already present, for the same reason as
# windows_%_installer_checksum.
chocolatey:
	rm -rf $(GOTMP)/bin/windows_amd64/chocolatey && cp -r winpkg/chocolatey $(GOTMP)/bin/windows_amd64/chocolatey
	perl -pi -e 's/REPLACE_DDEV_VERSION/$(NO_V_VERSION)/g' $(GOTMP)/bin/windows_amd64/chocolatey/*.nuspec
	perl -pi -e 's/REPLACE_DDEV_VERSION/$(VERSION)/g' $(GOTMP)/bin/windows_amd64/chocolatey/tools/*.ps1
	perl -pi -e 's/REPLACE_GITHUB_ORG/$(REPOSITORY_OWNER)/g' $(GOTMP)/bin/windows_amd64/chocolatey/*.nuspec $(GOTMP)/bin/windows_amd64/chocolatey/tools/*.ps1 #GITHUB_ORG is for testing, for example when the binaries are on rfay acct
	perl -pi -e "s/REPLACE_INSTALLER_CHECKSUM/$$(cat $(GOTMP)/bin/windows_amd64/ddev_windows_amd64_installer.exe.sha256.txt | awk '{ print $$1; }')/g" $(GOTMP)/bin/windows_amd64/chocolatey/tools/*
	if [[ "$(NO_V_VERSION)" =~ -g[0-9a-f]+ ]]; then \
		echo "Skipping chocolatey build on interim version"; \
	else \
		docker run --rm -v "/$(PWD)/$(GOTMP)/bin/windows_amd64/chocolatey:/tmp/chocolatey" -w "//tmp/chocolatey" linuturk/mono-choco pack ddev.nuspec; \
		echo "chocolatey package is in $(GOTMP)/bin/windows_amd64/chocolatey"; \
	fi

$(GOTMP)/bin/windows_amd64/mkcert.exe $(GOTMP)/bin/windows_amd64/mkcert_license.txt: $(MKCERT_SUMS)
	@mkdir -p $(GOTMP)/bin/windows_amd64
	$(CURL) --fail -S $(DOWNLOAD_RETRY) -JL -s -o $(GOTMP)/bin/windows_amd64/mkcert.exe "$(MKCERT_DOWNLOAD_URL)/mkcert-$(MKCERT_VERSION)-windows-amd64.exe" && \
	$(call check_mkcert_sum,$(GOTMP)/bin/windows_amd64/mkcert.exe,mkcert-$(MKCERT_VERSION)-windows-amd64.exe)
	$(CURL) --fail -sSL $(DOWNLOAD_RETRY) -o $(GOTMP)/bin/windows_amd64/mkcert_license.txt https://raw.githubusercontent.com/$(MKCERT_REPO)/$(MKCERT_VERSION)/LICENSE

$(GOTMP)/bin/windows_arm64/mkcert.exe $(GOTMP)/bin/windows_arm64/mkcert_license.txt: $(MKCERT_SUMS)
	@mkdir -p $(GOTMP)/bin/windows_arm64
	$(CURL) --fail -JL -S $(DOWNLOAD_RETRY) -s -o $(GOTMP)/bin/windows_arm64/mkcert.exe "$(MKCERT_DOWNLOAD_URL)/mkcert-$(MKCERT_VERSION)-windows-arm64.exe" && \
	$(call check_mkcert_sum,$(GOTMP)/bin/windows_arm64/mkcert.exe,mkcert-$(MKCERT_VERSION)-windows-arm64.exe)
	$(CURL) --fail -sSL $(DOWNLOAD_RETRY) -o $(GOTMP)/bin/windows_arm64/mkcert_license.txt https://raw.githubusercontent.com/$(MKCERT_REPO)/$(MKCERT_VERSION)/LICENSE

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

go-mod-update:
	@echo "bump golang dependencies: "
	go get -u ./...
	go mod tidy
	go mod vendor

quickstart-test: build dummy-project
	@echo "quickstart-test:"
	@echo DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH)
	@echo "Running ddev version check..."
	@$(DDEV_BINARY_FULLPATH) version
	export PATH="$(DDEV_PATH):$$PATH" DDEV_NO_INSTRUMENTATION=true CGO_ENABLED=$(CGO_ENABLED) DDEV_BINARY_FULLPATH=$(DDEV_BINARY_FULLPATH); bats docs/tests
WEBUI_E2E=pkg/webui/e2e

.PHONY: webui-e2e webui-e2e-real
# Browser tests of the `ddev gui` dashboard against a fake API, in Chromium
# and WebKit; no Docker.
webui-e2e:
	cd $(WEBUI_E2E) && npm ci --no-audit --no-fund && npx playwright install chromium webkit && npx playwright test --project=mocked --project=mocked-webkit

# Browser test of a real `ddev gui`, which starts and deletes a project.
webui-e2e-real: build
	cd $(WEBUI_E2E) && npm ci --no-audit --no-fund && npx playwright install chromium && DDEV_WEBUI_E2E=true DDEV_BINARY=$(DDEV_BINARY_FULLPATH) npx playwright test --project=real

.PHONY: gui
# Experimental Wails GUI app, a separate module; see gui/README.md.
# On Linux and Windows it lands next to the ddev built here. On macOS it is
# .gotmp/bin/darwin_universal/DDEV.app, linked next to ddev for `ddev gui`.
gui: build
	$(MAKE) -C gui VERSION=$(VERSION)
ifeq ($(BUILD_OS),darwin)
	ln -sfn ../darwin_universal/DDEV.app $(DDEV_PATH)/DDEV.app
endif

# bats refuses ever to exit until all processes started by it
# have exited. So we don't want to let bats/ddev start mutagen daemon
dummy-project: build
	mkdir -p ~/tmp/dummy-project && pushd ~/tmp/dummy-project >/dev/null && $(DDEV_BINARY_FULLPATH) config --performance-mode=mutagen >/dev/null 2>&1 && popd >/dev/null
	$(DDEV_BINARY_FULLPATH) start -y dummy-project >/dev/null 2>&1

DDEV_BINARY_FULLPATH:
	@echo $(DDEV_BINARY_FULLPATH)
version:
	@echo VERSION:$(VERSION)

clean: bin-clean

bin-clean:
	@rm -rf bin .cache
	$(shell if [ -d $(GOTMP) ]; then chmod -R u+w $(GOTMP) && rm -rf $(GOTMP); fi )

# print-ANYVAR prints the expanded variable
print-%: ; @echo $* = $($*)
