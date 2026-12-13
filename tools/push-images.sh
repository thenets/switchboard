#!/bin/sh
# tools/push-images.sh REGISTRY LDFLAGS IMAGE=DIR=BUILDARG...
#
# Builds each agent image for linux/amd64 and linux/arm64 and pushes it to
# REGISTRY as one multi-arch tag (REGISTRY/IMAGE), for a fresh install to
# pull (internal/host PullMissing; docs/install.md). make agent-images-push
# calls it; the release workflow runs that. Each IMAGE=DIR=BUILDARG names
# the tag, its build folder under containers/ and one optional build
# argument (NAME=VALUE). The Go binaries an image carries (sb-relay; the
# Linux CLI in main's) are built per CPU with LDFLAGS.
#
# A tag already in the registry is skipped: tags are immutable, so a
# changed image gets a new tag (the -relayN suffix, main's :N). Needs
# docker buildx with QEMU for the other CPU, and a login to the registry.
set -eu

REG=$1 LDFLAGS=$2
shift 2

exists() { docker buildx imagetools inspect "$1" >/dev/null 2>&1; }

for spec in "$@"; do
	img=${spec%%=*} rest=${spec#*=}
	dir=${rest%%=*} arg=${rest#*=}
	remote=$REG/$img
	if exists "$remote"; then
		echo "push-images: $remote is already published; skipped (bump the tag to change it)"
		continue
	fi
	set --
	for arch in amd64 arm64; do
		echo "push-images: $remote for linux/$arch"
		CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o containers/opencode/sb-relay ./cmd/sb-relay
		cp containers/opencode/sb-relay containers/claude/sb-relay
		cp containers/opencode/sb-relay containers/codex/sb-relay
		if [ "$dir" = containers/main ]; then
			CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o containers/main/switchboard ./cmd/switchboard
		fi
		if [ -n "$arg" ]; then
			docker buildx build --platform "linux/$arch" --provenance=false --build-arg "$arg" -t "$remote-$arch" --push "$dir"
		else
			docker buildx build --platform "linux/$arch" --provenance=false -t "$remote-$arch" --push "$dir"
		fi
		set -- "$@" "$remote-$arch"
	done
	docker buildx imagetools create -t "$remote" "$@"
	echo "push-images: $remote published"
done
