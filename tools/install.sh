#!/bin/sh
# Switchboard server installer (docs/install.md).
#
#   curl -fsSL https://dist.thenets.org/switchboard/install.sh | sh
#
# Selects and verifies the release for this OS and CPU, installs the server
# under ~/.local/share/switchboard, and starts its user service.
#
# Options (after `sh -s --` when piped):
#   --version X.Y.Z   that release instead of the latest
#   --skip-checks     do not stop when optional host prerequisites are missing
#   --no-key          do not ask for the API key
#   --no-service      install the files and the link, not the service
#   --dry-run         change nothing in the service: print `install`'s plan
#   --any-address     listen on every address, public ones too (RISKY)
#   --addr HOST:PORT  the loopback address and port (default 127.0.0.1:7317)
# Environment (tests, mirrors): SWITCHBOARD_RELEASE_URL is the folder the
# files are downloaded from (file:// works); SWITCHBOARD_PUBKEY the key
# the release is signed with.
#
# Uninstall: switchboard uninstall (the state stays; --purge deletes it).
set -eu

REPO=thenets/switchboard
PUBKEY=${SWITCHBOARD_PUBKEY:-5qwAL3M/hXG51lEkH3pl/jr3fP/c+K5ClHgVBJbnDMY=}
DOCS="https://github.com/$REPO/blob/main/docs/install.md"
DIST="https://dist.thenets.org/switchboard"

version="" skip_checks="" no_key="" no_service="" dry="" listen="--lan" addr=""
while [ $# -gt 0 ]; do
	case $1 in
	--version) version=${2:?--version needs X.Y.Z}; shift ;;
	--version=*) version=${1#*=} ;;
	--skip-checks) skip_checks=1 ;;
	--no-key) no_key=1 ;;
	--no-service) no_service=1 ;;
	--dry-run) dry=1 ;;
	--any-address) listen="--any-address" ;;
	--addr) addr=${2:?--addr needs HOST:PORT}; shift ;;
	--addr=*) addr=${1#*=} ;;
	-h|--help) sed -n '2,26p' "$0" 2>/dev/null || echo "see $DOCS"; exit 0 ;;
	*) echo "install.sh: unknown option $1 (see $DOCS)" >&2; exit 2 ;;
	esac
	shift
done

say() { printf '%s\n' "$*"; }
step() { printf '\n==> %s\n' "$*"; }
die() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

valid_version() { printf '%s\n' "$1" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; }
if [ -n "$version" ]; then
	valid_version "$version" || die "invalid version '$version': use X.Y.Z"
fi
mirror=${SWITCHBOARD_RELEASE_URL:-}
BASE="$DIST/stable"
if [ -n "$mirror" ]; then
	BASE=${mirror%/}
elif [ -n "$version" ]; then
	BASE="$DIST/releases/$version"
fi

# ---- the system ----

os=$(uname -s) arch=$(uname -m)
case $os in
Darwin) os=darwin ;;
Linux) os=linux ;;
MINGW*|MSYS*|CYGWIN*|Windows_NT)
	die "Windows is not a server platform. Install the server on a Mac or a Linux machine; a Windows PC joins it as a worker machine over SSH (switchboard machines add; docs/machines.md)." ;;
*) die "unsupported system $os: the server runs on macOS and Linux" ;;
esac
case $arch in
x86_64|amd64) arch=amd64 ;;
arm64|aarch64) arch=arm64 ;;
*) die "unsupported CPU $arch: releases are built for amd64 and arm64" ;;
esac

: "${HOME:?HOME is not set}"
DATA=${XDG_DATA_HOME:-$HOME/.local/share}/switchboard
CONFIG=${XDG_CONFIG_HOME:-$HOME/.config}/switchboard
BINDIR=$HOME/.local/bin

# ---- prerequisites ----

pkg_install() { # the command that installs packages here
	if [ "$os" = darwin ]; then
		echo "brew install"
	elif command -v apt-get >/dev/null 2>&1; then
		echo "sudo apt-get install -y"
	elif command -v dnf >/dev/null 2>&1; then
		echo "sudo dnf install -y"
	elif command -v pacman >/dev/null 2>&1; then
		echo "sudo pacman -S --noconfirm"
	elif command -v zypper >/dev/null 2>&1; then
		echo "sudo zypper install -y"
	else
		echo "(your package manager) install"
	fi
}

missing=""
need() { # need WHAT FIX
	missing="$missing
  - $1
      $2"
}

step "Checking what the server needs ($os/$arch)"
PKG=$(pkg_install)
OPENSSL_PACKAGE=openssl
[ "$os" != darwin ] || OPENSSL_PACKAGE=openssl@3
if [ "$os" = darwin ] && ! command -v brew >/dev/null 2>&1; then
	# shellcheck disable=SC2016 # printed for the user to run, not expanded here
	need "Homebrew (to install the rest)" '/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"'
fi
command -v curl >/dev/null 2>&1 || need "curl" "$PKG curl"
command -v tar >/dev/null 2>&1 || need "tar" "$PKG tar"
command -v tmux >/dev/null 2>&1 || need "tmux: every session runs in it" "$PKG tmux"
command -v git >/dev/null 2>&1 || need "git: channels clone projects with it" "$PKG git"
if [ "$os" = darwin ]; then
	if ! command -v colima >/dev/null 2>&1 || ! command -v docker >/dev/null 2>&1; then
		need "Colima and the Docker CLI: agents run in containers" "brew install colima docker && colima start --cpu 4 --memory 8 && brew services start colima"
	elif ! docker info >/dev/null 2>&1; then
		need "Docker is not answering (Colima is stopped)" "colima start --cpu 4 --memory 8 && brew services start colima"
	fi
else
	if command -v docker >/dev/null 2>&1 && docker -H unix:///var/run/docker.sock info >/dev/null 2>&1; then
		say "Linux Docker is answering. See $DOCS for the worker firewall check."
	elif command -v bwrap >/dev/null 2>&1; then
		say "Docker is unavailable. Main will check Bubblewrap and its private network before starting."
	else
		need "an answering local Docker Engine or Bubblewrap for Main" "$PKG bubblewrap   # or start the local Docker Engine"
	fi
fi
if [ -n "$missing" ]; then
	say "Missing:$missing"
	[ -n "$skip_checks" ] || die "install the prerequisites above, then run this again; or pass --skip-checks"
	say "(--skip-checks: going on)"
fi

# ---- download and verify ----

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
	sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
	die "neither sha256sum nor shasum is here: can't check the download"
fi

TMP=$(mktemp -d "${TMPDIR:-/tmp}/switchboard-install.XXXXXX")
trap 'rm -rf "$TMP"' EXIT INT TERM

fetch_url() {
	protocols='=https' redirects='=https'
	case $mirror in
	file:///*) protocols='=file'; redirects='=file' ;;
	http://*|https://*)
		if [ -n "$openssl3" ]; then
			protocols='=https,http' redirects='=https,http'
		fi ;;
	esac
	curl -fsSL --retry 3 --proto "$protocols" --proto-redir "$redirects" -o "$1" "$2"
}

fetch() {
	fetch_url "$TMP/$1" "$BASE/$1" || die "could not download $BASE/$1"
}

openssl3=""
openssl_tools=openssl
if [ "$os" = darwin ]; then
	openssl_tools="$openssl_tools /opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl"
fi
for o in $openssl_tools; do
	if command -v "$o" >/dev/null 2>&1 && "$o" version 2>/dev/null | grep -Eq '^OpenSSL ([3-9]|[1-9][0-9]+)\.'; then
		openssl3=$o
		break
	fi
done
decode() { tr -d '[:space:]' | "$openssl3" base64 -d -A; }
if [ -n "$openssl3" ]; then
	# Ed25519 SubjectPublicKeyInfo, followed by the raw 32-byte key.
	{ printf '\060\052\060\005\006\003\053\145\160\003\041\000'; printf '%s' "$PUBKEY" | decode; } > "$TMP/pub.der"
	"$openssl3" pkey -pubin -inform DER -in "$TMP/pub.der" -out "$TMP/pub.pem" 2>/dev/null || die "invalid Switchboard release public key"
fi
verify() {
	[ -n "$openssl3" ] || return 0
	decode < "$2" > "$TMP/sig.bin"
	if [ "$(wc -c < "$TMP/sig.bin" | tr -d ' ')" != 64 ] ||
		! "$openssl3" pkeyutl -verify -pubin -inkey "$TMP/pub.pem" -rawin -in "$1" -sigfile "$TMP/sig.bin" >/dev/null 2>&1; then
		die "${1##*/}: signature does not verify with the Switchboard release key"
	fi
	say "${1##*/}: signature OK (the Switchboard release key)"
}

case $mirror in
	http://*)
		[ -n "$openssl3" ] || die "an HTTP mirror needs OpenSSL 3 signature verification; use an HTTPS mirror"
		;;
esac

step "Downloading from $BASE"
asset_signature=""
if [ -n "$mirror" ] && fetch_url "$TMP/SHA256SUMS" "$BASE/SHA256SUMS" 2>/dev/null; then
	# Preserve the existing release-folder override for legacy mirrors.
	if [ -n "$openssl3" ]; then
		fetch SHA256SUMS.sig
		verify "$TMP/SHA256SUMS" "$TMP/SHA256SUMS.sig"
	fi
	line=$(awk -v os="$os" -v arch="$arch" -v version="$version" '
		$2 ~ ("^switchboard-[0-9]+[.][0-9]+[.][0-9]+-" os "-" arch "[.]tar[.]gz$") &&
		(version == "" || $2 == ("switchboard-" version "-" os "-" arch ".tar.gz")) { print; n++ }
		END { if (n != 1) exit 1 }
	' "$TMP/SHA256SUMS") || die "SHA256SUMS does not list exactly one requested build for $os/$arch"
	want=${line%%  *} file=${line#*  }
	rel=${file#switchboard-} rel=${rel%-"$os"-"$arch".tar.gz}
	url="$BASE/$file"
else
	command -v jq >/dev/null 2>&1 || die "jq is needed to read the release manifest ($PKG jq)"
	if [ -z "$mirror" ] && [ -n "$version" ] &&
		fetch_url "$TMP/manifest.json" "$DIST/stable/manifest.json" 2>/dev/null &&
		[ "$(jq -r '.version' "$TMP/manifest.json")" = "$version" ]; then
		# Current stable metadata and tarballs are stored on dist.
		BASE="$DIST/stable"
	else
		fetch manifest.json
	fi
	if [ -n "$openssl3" ]; then
		fetch manifest.json.sig
		verify "$TMP/manifest.json" "$TMP/manifest.json.sig"
	fi
	rel=$(jq -er --arg mirror "$mirror" '
		select(.schema == 1 and .app == "switchboard" and ($mirror != "" or .channel == "stable")) | .version | strings
	' "$TMP/manifest.json") ||
		die "invalid Switchboard release manifest"
	platform=$os artifact_arch=$arch
	[ "$os" != darwin ] || platform=macos
	[ "$arch" != amd64 ] || artifact_arch=x86_64
	file="switchboard-$rel-$os-$arch.tar.gz"
	jq -e --arg platform "$platform" --arg arch "$artifact_arch" --arg name "$file" '
		[.artifacts[] | select(.platform == $platform and .arch == $arch and .kind == "tar.gz")] |
		select(length == 1) | .[0] | select(.name == $name)
	' "$TMP/manifest.json" > "$TMP/artifact.json" || die "manifest does not list exactly one requested build for $os/$arch"
	want=$(jq -er '.sha256 | strings' "$TMP/artifact.json") || die "manifest has no SHA-256 for $file"
	url="$DIST/releases/$rel/$file"
	if [ -n "$mirror" ]; then
		url="$BASE/$file"
	elif [ "$(jq -er '.url | strings' "$TMP/artifact.json")" != "$url" ]; then
		die "manifest artifact URL differs from $url"
	fi
	if [ -n "$openssl3" ]; then
		jq -er '.signature | strings' "$TMP/artifact.json" > "$TMP/artifact.sig" || die "manifest has no signature for $file"
		asset_signature="$TMP/artifact.sig"
	fi
fi
valid_version "$rel" || die "invalid release version '$rel'"
[ -z "$version" ] || [ "$rel" = "$version" ] || die "received version $rel; requested $version"
[ "$file" = "switchboard-$rel-$os-$arch.tar.gz" ] || die "unexpected artifact name '$file'"
printf '%s\n' "$want" | grep -Eq '^[a-f0-9]{64}$' || die "invalid SHA-256 for $file"

fetch_url "$TMP/$file" "$url" || die "could not download $url"
got=$(sha256 "$TMP/$file")
[ "$got" = "$want" ] || die "$file: checksum $got, expected $want"
say "$file: checksum OK"
if [ -n "$asset_signature" ]; then
	verify "$TMP/$file" "$asset_signature"
fi
if [ -z "$openssl3" ]; then
	say "WARNING: release signature was not verified. The SHA-256 checksum passed. To verify signatures, install OpenSSL 3 ($PKG $OPENSSL_PACKAGE) and rerun the installer." >&2
fi

mkdir -p "$TMP/x"
tar -xzf "$TMP/$file" -C "$TMP/x" compat.json bin share
NEW="$TMP/x/bin/switchboard"
[ -x "$NEW" ] || die "$file holds no bin/switchboard"
say "$("$NEW" version)"

# ---- the API key ----

KEY="$CONFIG/anthropic-api-key"
if [ -s "$KEY" ]; then
	say ""
	say "API key: $KEY is there; kept."
elif [ -n "$no_key" ] || [ -n "$dry" ]; then
	say ""
	say "API key: not asked. Later: (umask 077; mkdir -p \"$CONFIG\" && cat > \"$KEY\")  then paste it and press Ctrl-D"
elif ! (: < /dev/tty) 2>/dev/null; then
	say ""
	say "API key: no terminal to ask on. Later: (umask 077; mkdir -p \"$CONFIG\" && cat > \"$KEY\")  then paste it and press Ctrl-D"
else
	step "The Anthropic API key"
	say "The main session, titles and voice cleanup use it; Claude Code agents too."
	say "It is kept in $KEY (only you can read it) and never printed."
	printf 'Paste the key, then Enter (empty: skip): ' > /dev/tty
	old=$(stty -g < /dev/tty)
	trap 'stty "$old" < /dev/tty 2>/dev/null; rm -rf "$TMP"' EXIT INT TERM
	stty -echo < /dev/tty
	IFS= read -r apikey < /dev/tty || apikey=""
	stty "$old" < /dev/tty
	printf '\n' > /dev/tty
	if [ -n "$apikey" ]; then
		(umask 077 && mkdir -p "$CONFIG" && printf '%s\n' "$apikey" > "$KEY")
		chmod 600 "$KEY"
		say "Saved."
	else
		say "Skipped. Later: (umask 077; mkdir -p \"$CONFIG\" && cat > \"$KEY\")"
	fi
	apikey=""
fi

# ---- install ----

if [ -n "$no_service" ] && [ -n "$dry" ]; then
	step "Would install $rel in $DATA/versions and link $BINDIR/switchboard (--no-service)"
elif [ -n "$no_service" ]; then
	step "Installing the files (--no-service)"
	dir="$DATA/versions/$rel"
	mkdir -p "$dir"
	cp -R "$TMP/x/." "$dir/"
	rm -f "$DATA/current"
	ln -s "versions/$rel" "$DATA/current"
else
	set -- "$listen"
	[ -z "$addr" ] || set -- "$@" --addr "$addr"
	[ -z "$dry" ] || set -- "$@" --dry-run
	step "Installing the service: switchboard install $*"
	"$NEW" install "$@"
fi

if [ -z "$dry" ]; then
	mkdir -p "$BINDIR"
	ln -sfn "$DATA/current/bin/switchboard" "$BINDIR/switchboard"
	say "Linked $BINDIR/switchboard"
	case ":$PATH:" in
	*":$BINDIR:"*) ;;
	*) say "Add it to your PATH (then open a new shell):  echo 'export PATH=\"\$HOME/.local/bin:\$PATH\"' >> ~/.profile" ;;
	esac
fi

# ---- next ----

if [ -n "$dry" ]; then
	say ""
	say "Dry run: nothing was installed. Run it again without --dry-run to install $rel."
	exit 0
fi

cat <<EOF

Switchboard $rel is installed.

Next:
  1. Check it:     switchboard doctor
  2. Pair the iPhone: switchboard pair   then scan the QR code with the
     Switchboard app (Add server). The phone must be on the same network,
     or on this machine's Tailscale network.
  3. Updates: the server downloads new releases by itself and the app's
     Server card shows them; apply with the Update button or
     switchboard update apply.

Other machines (Mac, Linux; Windows is coming) can run agents for this
server over SSH: switchboard machines add   (docs/machines.md)

Logs: switchboard logs -f   Uninstall: switchboard uninstall
Docs: $DOCS
EOF
