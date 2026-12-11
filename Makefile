.PHONY: build test agent-images

build:
	go build -o bin/switchboard ./cmd/switchboard

test:
	go vet ./...
	go test ./...

# Images for sandboxed agents (their key files name the tag).
OPENCODE_VERSION ?= 2.5.1
agent-images:
	docker build -t switchboard-opencode:$(OPENCODE_VERSION) --build-arg OPENCODE_VERSION=$(OPENCODE_VERSION) containers/opencode
	GOOS=linux GOARCH=$(DOCKER_ARCH) CGO_ENABLED=0 go build -o containers/main/switchboard ./cmd/switchboard
	docker build -t switchboard-main:1 containers/main

DOCKER_ARCH ?= $(shell docker info --format '{{.Architecture}}' 2>/dev/null | sed 's/aarch64/arm64/; s/x86_64/amd64/')

# iPhone app (ios/). The project is generated from ios/project.yml (xcodegen).
# ios-install: IOS_TEAM_ID is the developer team that signs (never written in
# the repo); IOS_DEVICE a paired iPhone's name or id (xcrun devicectl list devices).
IOS_TEAM_ID ?=
IOS_DEVICE  ?=
.PHONY: ios-project ios ios-install
ios-project:
	cd ios && xcodegen generate --quiet --spec project.yml

ios: ios-project ## build for the simulator
	xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme Switchboard -configuration Debug \
		-destination 'generic/platform=iOS Simulator' -derivedDataPath ios/build/DerivedData build

ios-install: ios-project ## build signed, install and launch on IOS_DEVICE (USB or Wi-Fi)
	@[ -n "$(IOS_TEAM_ID)" ] || { echo "set IOS_TEAM_ID"; exit 1; }
	@[ -n "$(IOS_DEVICE)" ] || { echo "set IOS_DEVICE:"; xcrun devicectl list devices; exit 1; }
	IOS_TEAM_ID='$(IOS_TEAM_ID)' xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme Switchboard \
		-configuration Debug -destination 'generic/platform=iOS' -derivedDataPath ios/build/DeviceDerivedData \
		-allowProvisioningUpdates -allowProvisioningDeviceRegistration build
	xcrun devicectl device install app --device '$(IOS_DEVICE)' ios/build/DeviceDerivedData/Build/Products/Debug-iphoneos/Switchboard.app
	xcrun devicectl device process launch --device '$(IOS_DEVICE)' org.thenets.switchboard
