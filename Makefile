# ClaudeCodeCommander build helpers.
#
# Host detection: Windows has no uname, but sets OS=Windows_NT.
ifeq ($(OS),Windows_NT)
  HOST_OS := windows
else
  HOST_OS := $(shell uname -s)
endif

ifeq ($(HOST_OS),Darwin)
# Wails v2.13 on the Xcode 26 SDK fails to link without this flag (the linker
# can't find the UTType symbol from UniformTypeIdentifiers). Persisted here so
# every build/dev invocation carries it — do not remove until Wails ships a fix.
# Scoped to macOS: UniformTypeIdentifiers is an Apple framework, and handing
# -framework to the MinGW or GNU linker fails the build outright.
export CGO_LDFLAGS := -framework UniformTypeIdentifiers
# Link against Xcode's SDK when Xcode is installed. On 2026-11-29 the Command
# Line Tools SDK (macOS 27.2) broke cgo links outright ("unknown architecture
# arm64e.x1-macos ... tapi error: malformed file") for both `wails build` and
# `go test`, even with xcode-select pointing at Xcode. An SDKROOT already set
# by the caller wins.
XCODE_SDK := /Applications/Xcode.app/Contents/Developer/Platforms/MacOSX.platform/Developer/SDKs/MacOSX.sdk
ifeq ($(origin SDKROOT),undefined)
ifneq ($(wildcard $(XCODE_SDK)),)
export SDKROOT := $(XCODE_SDK)
endif
endif
endif

ifeq ($(HOST_OS),windows)
  WAILS ?= $(USERPROFILE)\go\bin\wails.exe
  BUILD_DATE ?= $(shell powershell -NoProfile -Command "(Get-Date).ToUniversalTime().ToString('yyyy-MM-dd')")
  # The psmux-backed integration tests (tmux, ptybridge, wsterm) drive one
  # shared psmux server and wait on fixed timeouts for pwsh to start. Running
  # those packages concurrently blows the timeout budget and flakes, so keep
  # package execution serial on Windows.
  TESTFLAGS ?= -p 1
else
  WAILS ?= $(HOME)/go/bin/wails
  BUILD_DATE ?= $(shell date -u +%Y-%m-%d)
  TESTFLAGS ?=
endif

VERSION ?= 0.14.1
COMMIT ?= $(shell git rev-parse --short HEAD)
LDFLAGS := -X main.appVersion=$(VERSION) -X main.appCommit=$(COMMIT) -X main.appBuildDate=$(BUILD_DATE)

# dist/release/install package a macOS .app bundle (create-dmg, ditto,
# /Applications) and cannot work anywhere else. Refuse early, and only when one
# of them is actually the requested goal — a bare top-level $(error) would abort
# every target, including `build`, on a non-Darwin host. A recipe-level shell
# guard is no good either: make drives recipes through cmd.exe on Windows, where
# `[ ... ]` is not a command.
ifneq ($(HOST_OS),Darwin)
ifneq ($(filter dist release install,$(MAKECMDGOALS)),)
$(error '$(MAKECMDGOALS)' packages a macOS .app and only runs on macOS. On Windows build with .\build.ps1 — the exe lands in build\bin\commander-gui.exe)
endif
endif

.PHONY: build dev test vet check dist release install

build:
	$(WAILS) build -ldflags "$(LDFLAGS)"

dev:
	$(WAILS) dev

test:
	go test ./... $(TESTFLAGS)

vet:
	go vet ./...

# Cross-compile gate. Neither target ships today, but both compile files nothing
# else does, so without this they rot unnoticed: notify_other.go and
# projectdocs_open_other.go (the xdg-open opener) were compiled by NOTHING until
# `GOOS=linux` first passed on 2026-09-04, and notify_windows.go only ever gets
# exercised here on a mac. Compile only — no tests, since the stub-driven
# delegate tests are POSIX-only by design.
crosscompile:
	GOOS=linux go build ./...
	GOOS=windows go build ./...

# Everything, including the browser specs. CI deliberately does NOT run
# Playwright: the runner is Windows and would have to install browsers on every
# job, for specs that are a developer feedback loop rather than a release gate.
# So this is the pre-merge check to run locally.
#
# It matters more than a normal smoke run: two of those specs are the SOLE
# verification of correctness invariants rather than UI behaviour — that
# toggling optional sidebar content causes no pty resize or xterm change, and
# that the terminal's activity registration does not leak across session
# switches. Neither has any other coverage.
check: vet crosscompile test
	cd frontend && npm test
	cd frontend && npx playwright test

# Tier-(b) distribution (docs/BUNDLING_MACOS.md): ad-hoc build -> DMG.
# Recipients right-click -> Open once (unsigned) or `xattr -cr` the app.
dist: build
	rm -f build/bin/Commander.dmg
	create-dmg --volname "Commander" --app-drop-link 375 150 \
		build/bin/Commander.dmg build/bin/commander-gui.app

release: dist
	gh release create v$(VERSION) build/bin/Commander.dmg \
		--repo halalgami/CodingAgentCommander \
		--title "Commander v$(VERSION)" --generate-notes

# Build and install into /Applications as Commander.app. ditto preserves
# bundle structure/xattrs (plain cp can mangle .app bundles).
# Replacing the bundle under a running Commander leaves that process running
# from deleted files until it quits; on 2026-11-29 that quit hung and needed a
# Force Quit. Quit Commander (Cmd-Q) first. The check runs before the build so
# a refusal costs nothing.
install:
	@if pgrep -f '/Applications/Commander.app/Contents/MacOS/' >/dev/null; then \
		echo "Commander is running. Quit it (Cmd-Q), then run make install again." >&2; exit 1; \
	fi
	$(MAKE) build
	rm -rf /Applications/Commander.app
	ditto build/bin/commander-gui.app /Applications/Commander.app
	@echo "Installed /Applications/Commander.app"
