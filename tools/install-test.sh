#!/bin/sh
# Exercises the release installer with test Ed25519 keys and an offline dist tree.
set -eu
ROOT=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
export ROOT
tmp=$(mktemp -d "${TMPDIR:-/tmp}/switchboard-installer-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
export TEST_DIST="$tmp/dist" TEST_LOG="$tmp/urls" TEST_INSTALL_MARKER="$tmp/executed"
mkdir -p "$tmp/shim" "$tmp/file" "$TEST_DIST/stable"
version=8.7.6

openssl3=
for op in openssl /opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl; do
	if command -v "$op" >/dev/null 2>&1 && "$op" version | grep -q '^OpenSSL 3\.'; then
		openssl3=$(command -v "$op")
		break
	fi
done
[ -n "$openssl3" ] || { echo "installer test needs OpenSSL 3" >&2; exit 1; }
"$openssl3" genpkey -algorithm ed25519 -out "$tmp/key.pem"
SWITCHBOARD_PUBKEY=$("$openssl3" pkey -in "$tmp/key.pem" -pubout -outform DER | tail -c 32 | "$openssl3" base64 -A)
export SWITCHBOARD_PUBKEY
sign() {
	"$openssl3" pkeyutl -sign -inkey "$tmp/key.pem" -rawin -in "$1" | "$openssl3" base64 -A
}

cat > "$tmp/shim/curl" <<'SH'
#!/bin/sh
while [ "$#" -gt 1 ]; do
	case $1 in
	-o) dst=$2; shift ;;
	--proto) proto=$2; shift ;;
	--proto-redir) redirects=$2; shift ;;
	esac
	shift
done
url=$1
printf '%s\n' "$url" >> "$TEST_LOG"
case $url in
https://dist.thenets.org/switchboard/*) cp "$TEST_DIST/${url#https://dist.thenets.org/switchboard/}" "$dst" ;;
file://*)
	[ "$proto" = '=file' ] && [ "$redirects" = '=file' ]
	cp "${url#file://}" "$dst"
	;;
https://mirror.example/*)
	case $redirects in *http,|*http) cp "$TEST_DIST/stable/${url##*/}" "$dst" ;; *) exit 1 ;; esac
	;;
*) exit 1 ;;
esac
SH
cat > "$tmp/shim/uname" <<'SH'
#!/bin/sh
case $1 in
-s) printf '%s\n' "$TEST_OS" ;;
-m) printf '%s\n' "$TEST_ARCH" ;;
esac
SH
cat > "$tmp/shim/openssl" <<'SH'
#!/bin/sh
if [ "${TEST_NO_VERIFIER:-}" ]; then
	printf '%s\n' 'LibreSSL 3.3'
	exit 0
fi
exec "$TEST_OPENSSL" "$@"
SH
chmod +x "$tmp/shim/"*
export PATH="$tmp/shim:$PATH" TEST_OPENSSL="$openssl3" XDG_DATA_HOME="$tmp/data" XDG_CONFIG_HOME="$tmp/config"
mkdir -p "$tmp/stage/bin" "$tmp/stage/share"
cat > "$tmp/stage/bin/switchboard" <<'SH'
#!/bin/sh
touch "$TEST_INSTALL_MARKER"
printf '%s\n' 'signed installer fixture'
SH
chmod +x "$tmp/stage/bin/switchboard"
printf '{}\n' > "$tmp/stage/compat.json"

make_release() {
	v=$1
	out="$TEST_DIST/releases/$v"
	mkdir -p "$out"
	jq -n --arg v "$v" '{schema:1, app:"switchboard", version:$v, channel:"stable", artifacts:[]}' > "$out/manifest.json"
	for target in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
		os=${target%-*} arch=${target#*-}
		platform=$os cpu=$arch
		[ "$os" != darwin ] || platform=macos
		[ "$arch" != amd64 ] || cpu=x86_64
		f="switchboard-$v-$target.tar.gz"
		tar -czf "$out/$f" -C "$tmp/stage" compat.json bin share
		hash=$(shasum -a 256 "$out/$f" | cut -d' ' -f1)
		jq --arg name "$f" --arg p "$platform" --arg a "$cpu" --arg hash "$hash" --arg sig "$(sign "$out/$f")" \
			--arg url "https://dist.thenets.org/switchboard/releases/$v/$f" \
			'.artifacts += [{platform:$p,arch:$a,kind:"tar.gz",name:$name,sha256:$hash,url:$url,signature:$sig}]' \
			"$out/manifest.json" > "$out/new.json"
		mv "$out/new.json" "$out/manifest.json"
	done
	sign "$out/manifest.json" > "$out/manifest.json.sig"
}
make_release "$version"
make_release 8.7.5
stable="$TEST_DIST/releases/$version"
cp "$stable/manifest.json" "$stable/manifest.json.sig" "$TEST_DIST/stable/"
run() {
	rm -f "$TEST_INSTALL_MARKER"
	sh "$ROOT/tools/install.sh" --skip-checks --no-key --no-service --dry-run "$@" > "$tmp/output" 2>&1
}
reject() {
	if run "$@"; then
		cat "$tmp/output"
		echo "unexpected successful install" >&2
		exit 1
	fi
	[ ! -e "$TEST_INSTALL_MARKER" ]
}

export TEST_OS=Linux TEST_ARCH=x86_64
run
test -e "$TEST_INSTALL_MARKER"
grep -q 'manifest.json: signature OK' "$tmp/output"
grep -q 'linux-amd64.tar.gz: signature OK' "$tmp/output"
grep -q "^https://dist.thenets.org/switchboard/stable/manifest.json$" "$TEST_LOG"
for platform in Linux Darwin; do
	for cpu in x86_64 arm64; do
		(export TEST_OS="$platform" TEST_ARCH="$cpu"; run --version "$version")
		grep -q "Dry run:.*$version" "$tmp/output"
	done
done
# The current pinned release does not need versioned metadata upstream.
rm "$stable/manifest.json" "$stable/manifest.json.sig"
run --version "$version"
run --version 8.7.5
grep -q "^https://dist.thenets.org/switchboard/releases/8.7.5/manifest.json$" "$TEST_LOG"
artifact="switchboard-$version-linux-amd64.tar.gz"
cp "$stable/$artifact" "$tmp/original"
printf 'tamper' >> "$stable/$artifact"
reject
grep -q 'checksum' "$tmp/output"
mv "$tmp/original" "$stable/$artifact"
rm "$TEST_DIST/stable/manifest.json.sig"
reject
grep -q 'could not download.*manifest.json.sig' "$tmp/output"
printf 'invalid' > "$TEST_DIST/stable/manifest.json.sig"
reject
grep -q 'signature does not verify' "$tmp/output"
export TEST_NO_VERIFIER=1
run
grep -q 'WARNING: release signature was not verified' "$tmp/output"
test -e "$TEST_INSTALL_MARKER"

# A checksum-only install must neither use HTTP nor follow a downgrade.
export SWITCHBOARD_RELEASE_URL=http://mirror.example
reject
grep -q 'HTTP mirror needs OpenSSL 3' "$tmp/output"
export SWITCHBOARD_RELEASE_URL=https://mirror.example
reject
grep -q 'could not download https://mirror.example/manifest.json' "$tmp/output"
unset TEST_NO_VERIFIER SWITCHBOARD_RELEASE_URL

# Older release mirrors can still serve SHA256SUMS and its signature.
cp "$stable/$artifact" "$tmp/file/"
(cd "$tmp/file" && shasum -a 256 "$artifact" > SHA256SUMS)
sign "$tmp/file/SHA256SUMS" > "$tmp/file/SHA256SUMS.sig"
export SWITCHBOARD_RELEASE_URL="file://$tmp/file"
run --version "$version"
grep -q 'SHA256SUMS: signature OK' "$tmp/output"
reject --version 8.7.5
rm "$tmp/file/SHA256SUMS.sig"
reject
printf '%s\n' "installer release and mirror checks passed"
