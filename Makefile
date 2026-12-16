.PHONY: build test interaction-test ci main-test fmt-check agent-images sb-node machines-test version

# Version stamping (internal/version, docs/production.md §1). Every Go
# binary built here carries the same three values:
#   VERSION  X.Y.Z when HEAD is exactly at a clean tag vX.Y.Z, otherwise
#            dev-<git describe --always --dirty>; it also names sb-node's
#            folder on remote machines (docs/machines.md §5.3), so the
#            server and the sb-node it carries share it.
#   BUILD    git rev-list --count HEAD: later on main is always larger.
#   COMMIT   the full commit hash.
GIT_DESCRIBE := $(shell git describe --always --dirty 2>/dev/null)
GIT_TAG      := $(shell git describe --tags --exact-match --match 'v[0-9]*' 2>/dev/null)
VERSION ?= $(if $(and $(GIT_TAG),$(if $(findstring -dirty,$(GIT_DESCRIBE)),,clean)),$(patsubst v%,%,$(GIT_TAG)),dev-$(or $(GIT_DESCRIBE),unknown))
BUILD   ?= $(shell git rev-list --count HEAD 2>/dev/null || echo 0)
COMMIT  ?= $(shell git rev-parse HEAD 2>/dev/null)
# RELEASE_REPO: the public GitHub publisher ("owner/name"). dist
# synchronizes its releases and proxies its owner's ghcr.io agent images
# (docs/install.md, "For the maintainer"). The repository is
# stamped into every build (internal/version.ReleaseRepo). The release
# workflow publishes there: the repository it runs in, or another one (a
# public releases-only repository) with the RELEASE_REPO_TOKEN secret.
# Change it everywhere at once with: make set-release-repo REPO=owner/name
RELEASE_REPO ?= thenets/switchboard
LDFLAGS = -X switchboard/internal/version.Version=$(VERSION) \
	-X switchboard/internal/version.build=$(BUILD) \
	-X switchboard/internal/version.Commit=$(COMMIT) \
	-X switchboard/internal/version.ReleaseRepo=$(RELEASE_REPO)

build: sb-node
	go build -ldflags "$(LDFLAGS)" -o bin/sb-relay ./cmd/sb-relay
	go build -ldflags "$(LDFLAGS)" -o bin/switchboard ./cmd/switchboard

# version: what the next build will be stamped with.
version:
	@echo "version $(VERSION) build $(BUILD) commit $(COMMIT)"

test:
	go vet ./...
	go test ./...

# Offline conversation replays plus adjacent approval, recovery and delivery checks.
# Keep the explicit skip even on developer hosts configured for live smoke tests.
interaction-test: main-test
	go test -count=1 -v ./internal/server -skip 'Live' -run '^Test(AgentInteraction|ChannelAssistant|ChannelDelegation|MainAssignment|MainFreshAssignment|MainCodexWorker|MainCodingHarnessParity|MainFallback|MainContinuity|MCPAssistant|BugReports|SpokenGoodbye|VoiceCallEnd)'

# ci: the checks .forgejo/workflows/ci.yml runs on every push to main, to
# run here before pushing. The iOS app is not in it (docs/production.md,
# "Step 4: CI").
ci: fmt-check
	go vet ./...
	go test -race ./...
	$(MAKE) main-test
	$(MAKE) installer-test
	$(MAKE) build

# main-test: the main session's tool arguments (containers/main/args.mjs),
# with node's own test runner (no npm install needed).
main-test:
	node --test containers/main/*.test.mjs

installer-test:
	sh tools/install-test.sh

# fmt-check: fails, listing them, when tracked Go files are not gofmt'ed.
fmt-check:
	@out=$$(git ls-files -z '*.go' | xargs -0 gofmt -l); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

# sb-node for every machine the server can reach: 3 OSes x 2 CPUs, static,
# with a SHA-256 list the server checks before copying one.
SB_NODE_DIR ?= share/switchboard/sb-node
SB_NODE_TARGETS = linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64
sb-node:
	mkdir -p $(SB_NODE_DIR)
	@for t in $(SB_NODE_TARGETS); do \
		os=$${t%-*}; arch=$${t#*-}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "sb-node $$t"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" \
			-o $(SB_NODE_DIR)/$$t/sb-node$$ext ./cmd/sb-node || exit 1; \
	done
	echo "$(VERSION)" > $(SB_NODE_DIR)/VERSION
	cd $(SB_NODE_DIR) && shasum -a 256 */sb-node* > SHA256SUMS

# release: the server's release tarballs for dist.thenets.org
# (docs/production.md, "Step 6"), one per OS/arch, into bin/release/VERSION/:
#   make release VERSION=0.1.0
# VERSION must be X.Y.Z; BUILD and COMMIT are HEAD's, and the tree must be
# clean. GitHub Actions publishes releases for dist to sync.
# release-publish is the legacy direct dist upload path.
# A version keeps its build forever: to republish one later, pass BUILD.
RELEASE_DIR  = bin/release/$(VERSION)
DIST        ?= dist
DIST_CHANNEL ?= beta
.PHONY: release release-publish
release:
	tools/release.sh '$(VERSION)' '$(BUILD)' '$(COMMIT)' '$(RELEASE_DIR)' '$(RELEASE_REPO)'

# release-sign: manifest.json, manifest.json.sig and SHA256SUMS.sig for a
# release on GitHub (what .github/workflows/release.yml does), signed with
# SWITCHBOARD_SIGNING_KEY or an explicit SIGNING_KEY_FILE.
.PHONY: release-sign
release-sign:
	@[ -f '$(RELEASE_DIR)/compat.json' ] || { echo "no $(RELEASE_DIR): make release VERSION=$(VERSION) first"; exit 1; }
	go run ./tools/release-manifest -dir '$(RELEASE_DIR)' -version '$(VERSION)' -key-file '$(SIGNING_KEY_FILE)' \
		-build "$$(sed -n 's/.*"build": \([0-9]*\).*/\1/p' '$(RELEASE_DIR)/compat.json')" \
		-commit "$$(sed -n 's/.*"commit": "\([0-9a-f]*\)".*/\1/p' '$(RELEASE_DIR)/compat.json')" \
		-url-base 'https://dist.thenets.org/switchboard/releases/$(VERSION)' \
		-notes-url 'https://github.com/$(RELEASE_REPO)/releases/tag/v$(VERSION)'

# set-release-repo: change the GitHub repository in every file that names
# it (this Makefile's RELEASE_REPO, install.sh, the dist page, the docs):
#   make set-release-repo REPO=owner/name
RELEASE_REPO_FILES = tools/install.sh dist.toml docs/dist-about.md docs/install.md README.md
.PHONY: set-release-repo
set-release-repo:
	@case '$(REPO)' in */*) ;; *) echo "usage: make set-release-repo REPO=owner/name"; exit 1 ;; esac
	@grep -l '$(RELEASE_REPO)' $(RELEASE_REPO_FILES) | while read -r f; do \
		sed 's#$(RELEASE_REPO)#$(REPO)#g' "$$f" > "$$f.tmp" && mv "$$f.tmp" "$$f" && echo "$$f"; done
	@sed 's#^RELEASE_REPO ?= .*#RELEASE_REPO ?= $(REPO)#' Makefile > Makefile.tmp && mv Makefile.tmp Makefile && echo Makefile

release-publish:
	@[ -f '$(RELEASE_DIR)/compat.json' ] || { echo "no $(RELEASE_DIR): make release VERSION=$(VERSION) first"; exit 1; }
	$(DIST) publish --app-config dist.toml --version '$(VERSION)' --build "$$(sed -n 's/.*"build": \([0-9]*\).*/\1/p' '$(RELEASE_DIR)/compat.json')" \
		--channel '$(DIST_CHANNEL)' --commit "$$(sed -n 's/.*"commit": "\([0-9a-f]*\)".*/\1/p' '$(RELEASE_DIR)/compat.json')" '$(RELEASE_DIR)'
	$(DIST) verify '$(DIST_BASE_URL)/switchboard/$(DIST_CHANNEL)/'

DIST_BASE_URL ?= https://dist.thenets.org

# machines-test: the remote-machines scenarios (docs/machines.md §10)
# against two throwaway machine containers on a private Docker network,
# driven from a third container. Nothing is published to this Mac or the
# LAN, and the live server is never touched. The containers are removed
# afterwards; the images stay.
machines-test:
	test/machines/run.sh

# Images for sandboxed agents (their key files name the tag).
OPENCODE_VERSION ?= 2.5.1
# The image's own revision (the relay inside it); the key file names the tag.
OPENCODE_IMAGE ?= switchboard-opencode:$(OPENCODE_VERSION)-relay3
# Claude Code, pinned (docs/harnesses.md); internal/agent/agents/claude.toml
# names the tag.
CLAUDE_VERSION ?= 2.1.346
CLAUDE_IMAGE ?= switchboard-claude:$(CLAUDE_VERSION)-relay4
# Codex CLI and its app-server protocol (internal/native/codex.go).
CODEX_VERSION ?= 0.177.4
CODEX_IMAGE ?= switchboard-codex:$(CODEX_VERSION)-relay2
# The main session; internal/agent/agents/main.toml names the tag.
MAIN_IMAGE ?= switchboard-main:11
.PHONY: agent-images claude-image agent-images-push print-images print-release-repo
agent-images: sb-relay
	docker build -t $(CODEX_IMAGE) --build-arg CODEX_VERSION=$(CODEX_VERSION) containers/codex
	docker build -t $(OPENCODE_IMAGE) --build-arg OPENCODE_VERSION=$(OPENCODE_VERSION) containers/opencode
	docker build -t $(CLAUDE_IMAGE) --build-arg CLAUDE_VERSION=$(CLAUDE_VERSION) containers/claude
	GOOS=linux GOARCH=$(DOCKER_ARCH) CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o containers/main/switchboard ./cmd/switchboard
	docker build -t $(MAIN_IMAGE) containers/main

# agent-images-push: build the four images for linux/amd64 and
# linux/arm64 and push them to REGISTRY (the release workflow:
# ghcr.io/<owner>), where a fresh install pulls them (host.PullMissing).
# A tag already in the registry is left as it is: tags are immutable, so
# a change to an image ships with a new tag (the -relayN suffix, main's :N).
REGISTRY ?=
agent-images-push:
	@[ -n '$(REGISTRY)' ] || { echo "usage: make agent-images-push REGISTRY=ghcr.io/OWNER"; exit 1; }
	tools/push-images.sh '$(REGISTRY)' '$(LDFLAGS)' \
		'$(OPENCODE_IMAGE)=containers/opencode=OPENCODE_VERSION=$(OPENCODE_VERSION)' \
		'$(CLAUDE_IMAGE)=containers/claude=CLAUDE_VERSION=$(CLAUDE_VERSION)' \
		'$(CODEX_IMAGE)=containers/codex=CODEX_VERSION=$(CODEX_VERSION)' \
		'$(MAIN_IMAGE)=containers/main='

# print-images: the agent images' tags, one a line (tests, CI).
print-images:
	@echo $(OPENCODE_IMAGE); echo $(CLAUDE_IMAGE); echo $(CODEX_IMAGE); echo $(MAIN_IMAGE)

print-release-repo:
	@echo $(RELEASE_REPO)

# claude-image: only Claude Code's image.
claude-image: sb-relay
	docker build -t $(CLAUDE_IMAGE) --build-arg CLAUDE_VERSION=$(CLAUDE_VERSION) containers/claude

# sb-relay: the structured-mode relay, a static Linux binary copied into
# the agent images (docs/native-sessions.md §3.1).
.PHONY: sb-relay
sb-relay:
	GOOS=linux GOARCH=$(DOCKER_ARCH) CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o containers/opencode/sb-relay ./cmd/sb-relay
	cp containers/opencode/sb-relay containers/claude/sb-relay
	cp containers/opencode/sb-relay containers/codex/sb-relay

DOCKER_ARCH ?= $(shell docker info --format '{{.Architecture}}' 2>/dev/null | sed 's/aarch64/arm64/; s/x86_64/amd64/')

# iPhone app (ios/). The project is generated from ios/project.yml (xcodegen).
# ios-install: IOS_TEAM_ID is the developer team that signs (never written in
# the repo); IOS_DEVICE a paired iPhone's name or id (xcrun devicectl list devices).
IOS_TEAM_ID ?=
IOS_DEVICE  ?=
.PHONY: ios-project ios ios-test ios-uitest ios-uitest-channels ios-install testflight
ios-project:
	cd ios && xcodegen generate --quiet --spec project.yml

ios: ios-project ## build for the simulator
	xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme Switchboard -configuration Debug \
		-destination 'generic/platform=iOS Simulator' -derivedDataPath ios/build/DerivedData build

IOS_SIM ?= iPhone 17 Pro

# Synthetic, local session workloads. Keep generated inputs and Xcode results
# out of ordinary builds. The deterministic Go tests also run under make ci.
.PHONY: perf-fixtures perf-go perf-check perf-report perf-ios perf-ios-ui perf-device
perf-fixtures:
	go run ./tools/sessionperf -out ios/build/sessionperf

PERF_COUNT ?= 3
perf-go:
	go test ./internal/native ./internal/server -run '^$$' -bench 'SessionJournal|SessionHTTP|EventsReconnect' -benchmem -benchtime=3x -count=$(PERF_COUNT)

# Side-by-side wire metrics for the same history and legacy/opt-in clients.
perf-report:
	go test ./internal/server -run '^TestSessionHTTPWorkload$$' \
		-bench '^BenchmarkSessionHTTP$$/^(representative|large|stress)$$/^(legacy|batch)$$/^(100|2000|full)$$' \
		-benchtime=5x -benchmem -count=$(PERF_COUNT)

perf-check:
	go test ./internal/sessionperf ./internal/native ./internal/server -run 'Fixture|SessionJournal|SessionHTTP|Catch[Uu]p' -count=1

PERF_DESTINATION ?= platform=iOS Simulator,name=$(IOS_SIM)
PERF_XCODE = xcodebuild -project ios/Switchboard.xcodeproj -configuration Debug \
	-destination '$(PERF_DESTINATION)' -parallel-testing-enabled NO \
	-derivedDataPath ios/build/PerfDerivedData SB_PERF=1 $(PERF_SIGNING)

perf-ios: perf-fixtures ios-project
	$(PERF_XCODE) -scheme SwitchboardPerfTests -only-testing:SwitchboardPerfTests/SessionPerfTests test

perf-ios-ui: perf-fixtures ios-project
	TEST_RUNNER_SB_PERF=1 TEST_RUNNER_SB_PERF_UI_PROFILE='$(or $(PERF_PROFILE),representative)' \
		TEST_RUNNER_SB_PERF_LEGACY='$(or $(PERF_LEGACY),0)' \
		TEST_RUNNER_SB_PERF_CYCLES='$(or $(PERF_CYCLES),0)' \
		$(PERF_XCODE) -scheme SwitchboardUI -only-testing:SwitchboardUITests/SessionPerfUITests test

perf-device:
	@test -n "$(IOS_TEAM_ID)" && test -n "$(IOS_DEVICE)" || { echo 'Set IOS_TEAM_ID and IOS_DEVICE (device ID)'; exit 1; }
	$(MAKE) -j1 perf-ios perf-ios-ui PERF_DESTINATION='platform=iOS,id=$(IOS_DEVICE)' \
		PERF_SIGNING='DEVELOPMENT_TEAM=$(IOS_TEAM_ID)'

# ios-test: the app unit tests in a simulator.
ios-test: ios-project
	xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme Switchboard -configuration Debug \
		-destination 'platform=iOS Simulator,name=$(IOS_SIM)' -derivedDataPath ios/build/DerivedData test

# ios-uitest: drives the app in a simulator paired with a test server.
# SB_MAIN is the test main session, SB_SCRATCH a disposable worker, and
# SB_VOICE_CHANNEL an echo channel. SB_WORKER can select a separate terminal.
ios-uitest: ios-project
	TEST_RUNNER_SB_MAIN='$(SB_MAIN)' TEST_RUNNER_SB_SCRATCH='$(SB_SCRATCH)' TEST_RUNNER_SB_WORKER='$(SB_WORKER)' \
	TEST_RUNNER_SB_VOICE_CHANNEL='$(SB_VOICE_CHANNEL)' xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme SwitchboardUI -configuration Debug \
		-destination 'platform=iOS Simulator,name=$(IOS_SIM)' -derivedDataPath ios/build/DerivedData test

# ios-uitest-channels: a channel's page (send, busy, done, stop, archive)
# against a TEST server (serve --no-sandbox, its own --state, port and
# --tmux-socket), never the live one. SB_CHANNEL: a channel there whose
# agent answers; SB_PAIR_LINK: a pairing link of that server, for a fresh
# simulator. IOS_SIM_ID: that simulator's id.
ios-uitest-channels: ios-project
	TEST_RUNNER_SB_CHANNEL=$(SB_CHANNEL) TEST_RUNNER_SB_PAIR_LINK='$(SB_PAIR_LINK)' xcodebuild -quiet -project ios/Switchboard.xcodeproj \
		-scheme SwitchboardUI -configuration Debug -destination 'id=$(IOS_SIM_ID)' -derivedDataPath .build-ios \
		-only-testing:SwitchboardUITests/ChannelsUITests test

ios-install: ios-project ## build signed, install and launch on IOS_DEVICE (USB or Wi-Fi)
	@[ -n "$(IOS_TEAM_ID)" ] || { echo "set IOS_TEAM_ID"; exit 1; }
	@[ -n "$(IOS_DEVICE)" ] || { echo "set IOS_DEVICE:"; xcrun devicectl list devices; exit 1; }
	IOS_TEAM_ID='$(IOS_TEAM_ID)' xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme Switchboard \
		-configuration Debug -destination 'generic/platform=iOS' -derivedDataPath ios/build/DeviceDerivedData \
		-allowProvisioningUpdates -allowProvisioningDeviceRegistration CURRENT_PROJECT_VERSION=$(IOS_BUILD) build
	@echo "build $(IOS_BUILD) (shown at the bottom of the access page)"
	xcrun devicectl device install app --device '$(IOS_DEVICE)' ios/build/DeviceDerivedData/Build/Products/Debug-iphoneos/Switchboard.app
	xcrun devicectl device process launch --device '$(IOS_DEVICE)' org.thenets.switchboard

# testflight: archive a release build and upload it to App Store Connect, with
# the Apple account signed in to Xcode (Settings > Accounts). The build number
# is a timestamp, so every upload is newer than the last.
# Or, without a signed-in account, an App Store Connect API key: ASC_KEY_ID and
# ASC_ISSUER_ID (not secret), with the .p8 at
# ~/.appstoreconnect/private_keys/AuthKey_<ASC_KEY_ID>.p8 (never in the repo).
IOS_BUILD ?= $(shell date -u +%Y%m%d%H%M)
ASC_KEY_ID ?=
ASC_ISSUER_ID ?=
ASC_AUTH = $(if $(ASC_KEY_ID),-authenticationKeyPath $(HOME)/.appstoreconnect/private_keys/AuthKey_$(ASC_KEY_ID).p8 -authenticationKeyID $(ASC_KEY_ID) -authenticationKeyIssuerID $(ASC_ISSUER_ID))
testflight: ios-project
	@[ -n "$(IOS_TEAM_ID)" ] || { echo "set IOS_TEAM_ID"; exit 1; }
	rm -rf ios/build/Switchboard.xcarchive ios/build/upload
	IOS_TEAM_ID='$(IOS_TEAM_ID)' xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme Switchboard \
		-configuration Release -destination 'generic/platform=iOS' -derivedDataPath ios/build/ArchiveDerivedData \
		-archivePath ios/build/Switchboard.xcarchive -allowProvisioningUpdates $(ASC_AUTH) \
		CURRENT_PROJECT_VERSION=$(IOS_BUILD) archive
	sed 's/TEAM_ID/$(IOS_TEAM_ID)/' ios/ExportOptions.plist > ios/build/ExportOptions.plist
	xcodebuild -exportArchive -archivePath ios/build/Switchboard.xcarchive \
		-exportOptionsPlist ios/build/ExportOptions.plist -exportPath ios/build/upload -allowProvisioningUpdates $(ASC_AUTH)

# Temporary: files AirDropped to this Mac move from ~/Downloads to inbox/
# (git-ignored), where Claude can read them. Only AirDrop's files (their
# quarantine attribute names sharingd), never browser downloads. macOS has to
# let bin/airdrop-inbox read Downloads (System Settings → Privacy & Security
# → Files and Folders); the log says so when it can't.
AIRDROP_LABEL = org.thenets.airdrop-inbox
AIRDROP_PLIST = $(HOME)/Library/LaunchAgents/$(AIRDROP_LABEL).plist
.PHONY: airdrop-inbox-on airdrop-inbox-off
airdrop-inbox-on:
	go build -o bin/airdrop-inbox ./tools/airdrop-inbox
	mkdir -p inbox $(HOME)/.local/state
	sed -e 's|@LABEL@|$(AIRDROP_LABEL)|' -e 's|@BIN@|$(CURDIR)/bin/airdrop-inbox|' \
		-e 's|@FROM@|$(HOME)/Downloads|' -e 's|@TO@|$(CURDIR)/inbox|' \
		-e 's|@LOG@|$(HOME)/.local/state/airdrop-inbox.log|' \
		tools/airdrop-inbox/agent.plist > $(AIRDROP_PLIST)
	launchctl bootout gui/$$(id -u)/$(AIRDROP_LABEL) 2>/dev/null || true
	launchctl bootstrap gui/$$(id -u) $(AIRDROP_PLIST)
	@echo "on: AirDropped files go to $(CURDIR)/inbox (log: ~/.local/state/airdrop-inbox.log)"

airdrop-inbox-off:
	launchctl bootout gui/$$(id -u)/$(AIRDROP_LABEL) 2>/dev/null || true
	rm -f $(AIRDROP_PLIST)
	@echo "off: AirDropped files stay in ~/Downloads (inbox/ is kept)"
