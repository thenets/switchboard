#!/bin/sh
# tools/release.sh VERSION BUILD COMMIT OUTDIR [RELEASE_REPO]
#
# Builds a server release (docs/production.md, "Step 6"): for each of
# darwin/arm64, darwin/amd64, linux/amd64 and linux/arm64, a tarball
#
#   switchboard-VERSION-OS-ARCH.tar.gz
#     compat.json                       the compatibility numbers (tools/release-compat)
#     bin/sb-relay                      the host worker relay
#     bin/switchboard                   the server and CLI, for OS/ARCH
#     share/switchboard/main-runtime/   Linux Main runtime for Bubblewrap
#     share/switchboard/sb-node/        every sb-node build (6 targets), VERSION, SHA256SUMS
#
# plus SHA256SUMS of the tarballs and install.sh (tools/install.sh, naming
# RELEASE_REPO), which is the layout of
# ~/.local/share/switchboard/versions/VERSION/ that
# `switchboard install` makes, so the updater unpacks it there as is.
# Every binary is static (CGO_ENABLED=0), -trimpath, stamped with VERSION,
# BUILD, COMMIT and RELEASE_REPO (its publisher).
# make release calls this; it refuses a dirty tree. tools/release-manifest
# signs the result (make release-sign, or the release workflow).
set -eu

VERSION=$1 BUILD=$2 COMMIT=$3 OUT=$4 REPO=${5:-CHANGEME/switchboard}
case $VERSION in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) echo "release: VERSION must be X.Y.Z, not '$VERSION'" >&2; exit 1 ;;
esac
case $BUILD in
	''|*[!0-9]*) echo "release: BUILD must be a number" >&2; exit 1 ;;
esac
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
	echo "release: the working tree has uncommitted changes; release from a clean commit" >&2
	exit 1
fi
if [ -e "$OUT" ]; then
	echo "release: $OUT exists; a release is built once (remove it by hand to rebuild)" >&2
	exit 1
fi

case $REPO in
	*/*) ;;
	*) echo "release: RELEASE_REPO must be owner/name, not '$REPO'" >&2; exit 1 ;;
esac
case $REPO in
	CHANGEME/*) echo "release: warning: RELEASE_REPO is still the placeholder $REPO: official updates still use dist" >&2 ;;
esac

LDFLAGS="-X switchboard/internal/version.Version=$VERSION -X switchboard/internal/version.build=$BUILD -X switchboard/internal/version.Commit=$COMMIT -X switchboard/internal/version.ReleaseRepo=$REPO"
STAGE=$OUT/stage
mkdir -p "$STAGE/common/share/switchboard/sb-node"

# sb-node for every machine the server can reach, as make sb-node does.
for t in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64; do
	os=${t%-*} arch=${t#*-} ext=
	[ "$os" = windows ] && ext=.exe
	echo "sb-node $t"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
		-o "$STAGE/common/share/switchboard/sb-node/$t/sb-node$ext" ./cmd/sb-node
done
echo "$VERSION" > "$STAGE/common/share/switchboard/sb-node/VERSION"
(cd "$STAGE/common/share/switchboard/sb-node" && shasum -a 256 */sb-node* > SHA256SUMS)

# compat.json, from the same source and stamp (run on this machine).
go run -trimpath -ldflags "$LDFLAGS" ./tools/release-compat > "$STAGE/common/compat.json"
cp "$STAGE/common/compat.json" "$OUT/compat.json"

# tar without the builder's user name, extended attributes or AppleDouble files.
if tar --version 2>/dev/null | grep -q 'GNU tar'; then
	TAROPTS="--owner=0 --group=0 --numeric-owner"
else
	TAROPTS="--uid 0 --gid 0 --uname root --gname root --no-xattrs --no-mac-metadata"
fi
export COPYFILE_DISABLE=1

for t in darwin-arm64 darwin-amd64 linux-amd64 linux-arm64; do
	os=${t%-*} arch=${t#*-}
	d=$STAGE/$t
	mkdir -p "$d/bin"
	cp -R "$STAGE/common/." "$d/"
	echo "switchboard $t"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "$d/bin/switchboard" ./cmd/switchboard
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "$d/bin/sb-relay" ./cmd/sb-relay
	if [ "$os" = linux ]; then
		image=${MAIN_RUNTIME_IMAGE:-dist.thenets.org/switchboard/main:$(make -s print-images | sed -n 's/^switchboard-main://p')}
		tools/package-main-runtime.sh "$image" "$arch" "$d/share/switchboard/main-runtime"
	fi
	chmod -R u=rwX,go=rX "$d"
	# shellcheck disable=SC2086
	(cd "$d" && tar $TAROPTS -czf "../../switchboard-$VERSION-$t.tar.gz" compat.json bin share)
done
(cd "$OUT" && shasum -a 256 switchboard-*.tar.gz > SHA256SUMS)
# The install script, naming this release's repository.
sed "s#^REPO=.*#REPO=$REPO#" tools/install.sh > "$OUT/install.sh"
chmod 0755 "$OUT/install.sh"
rm -rf "$STAGE"
echo "release $VERSION (build $BUILD, $COMMIT) in $OUT:"
ls -l "$OUT"
