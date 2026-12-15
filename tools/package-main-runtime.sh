#!/bin/sh
# Copy a minimal regular-file Linux filesystem from the published Main image.
# Bubblewrap mounts this signed release payload as the root of its namespace.
set -eu

image=$1 arch=$2 root=$3
case $arch in
amd64) multi=x86_64-linux-gnu loader=lib64/ld-linux-x86-64.so.2 sdk=x64 ;;
arm64) multi=aarch64-linux-gnu loader=lib/ld-linux-aarch64.so.1 sdk=arm64 ;;
*) echo "unsupported Main runtime CPU: $arch" >&2; exit 1 ;;
esac

case $image in
*/*) docker pull --platform "linux/$arch" "$image" ;;
esac
cid=$(docker create --platform "linux/$arch" "$image")
trap 'docker rm -v "$cid" >/dev/null' EXIT
trap 'exit 1' HUP INT TERM

copy() {
	mkdir -p "$root/$(dirname "$1")"
	docker cp -L "$cid:/$1" "$root/$1"
}

mkdir -p "$root/app" "$root/proc" "$root/dev" "$root/tmp" "$root/home/node" "$root/switchboard" \
	"$root/run/sb-main" "$root/run/switchboard" "$root/run/anthropic" "$root/etc"
touch "$root/run/switchboard/client.json" "$root/run/anthropic/api-key"
copy usr/local/bin/node
copy "$loader"
for lib in libdl.so.2 libstdc++.so.6 libm.so.6 libgcc_s.so.1 libpthread.so.0 libc.so.6 librt.so.1; do
	copy "lib/$multi/$lib"
done
copy bin/sh
mkdir "$root/app/node_modules"
docker cp "$cid:/app/node_modules/." "$root/app/node_modules"
rm -rf "$root/app/node_modules/.bin"
cp containers/main/main.mjs containers/main/args.mjs containers/main/working-state.mjs containers/main/package.json "$root/app"
touch "$root/usr/local/bin/switchboard"
printf '%s\n' 'root:x:0:0:root:/root:/bin/sh' 'node:x:1000:1000:node:/home/node:/bin/sh' > "$root/etc/passwd"
printf '%s\n' 'root:x:0:' 'node:x:1000:' > "$root/etc/group"
test -x "$root/app/node_modules/@anthropic-ai/claude-agent-sdk-linux-$sdk/claude"
if [ -n "$(find "$root" -type l -print)" ]; then
	echo "Main runtime contains unexpected symbolic links" >&2
	exit 1
fi
