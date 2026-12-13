#!/bin/sh
# Switchboard server installer (docs/install.md).
#
#   curl -fsSL https://github.com/thenets/switchboard/releases/latest/download/install.sh | sh
#
# It detects the system and CPU, downloads that release's tarball from
# GitHub Releases, checks it against SHA256SUMS (and SHA256SUMS' ed25519
# signature when OpenSSL 3 is there), installs it under
# ~/.local/share/switchboard (no sudo), asks once for the Anthropic API key
# (hidden; ~/.config/switchboard/anthropic-api-key, mode 0600), and runs
# `switchboard install --lan`: a LaunchAgent on macOS, a systemd user unit
# on Linux, listening on this machine's private addresses only.
#
# Options (after `sh -s --` when piped):
#   --version X.Y.Z   that release instead of the latest
#   --skip-checks     do not stop when tmux, git or Docker is missing
#   --no-key          do not ask for the API key
#   --no-service      install the files and the link, not the service
#   --dry-run         change nothing in the service: print `install`'s plan
#   --any-address     listen on every address, public ones too (RISKY)
#   --addr HOST:PORT  the loopback address and port (default 127.0.0.1:7317)
# Environment (tests, mirrors): SWITCHBOARD_RELEASE_URL is the folder the
# files are downloaded from (file:// works); SWITCHBOARD_PUBKEY the key
# SHA256SUMS is signed with.
#
# Uninstall: switchboard uninstall (the state stays; --purge deletes it).
set -eu

REPO=thenets/switchboard
PUBKEY=${SWITCHBOARD_PUBKEY:-5qwAL3M/hXG51lEkH3pl/jr3fP/c+K5ClHgVBJbnDMY=}
DOCS="https://github.com/$REPO/blob/main/docs/install.md"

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

case $REPO in CHANGEME/*)
	[ -n "${SWITCHBOARD_RELEASE_URL:-}" ] || die "this install.sh names no GitHub repository yet (REPO=$REPO); set SWITCHBOARD_RELEASE_URL" ;;
esac
if [ -n "${SWITCHBOARD_RELEASE_URL:-}" ]; then
	BASE=${SWITCHBOARD_RELEASE_URL%/}
elif [ -n "$version" ]; then
	BASE="https://github.com/$REPO/releases/download/v$version"
else
	BASE="https://github.com/$REPO/releases/latest/download"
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

HOME=${HOME:?HOME is not set}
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
	if ! command -v docker >/dev/null 2>&1; then
		need "Docker: agents run in containers" "$PKG docker.io   # or: curl -fsSL https://get.docker.com | sh
      sudo usermod -aG docker \"\$USER\"   # then log out and in again"
	elif ! docker info >/dev/null 2>&1; then
		need "Docker is not answering, or this user may not use it" "sudo systemctl enable --now docker && sudo usermod -aG docker \"\$USER\"   # then log out and in again"
	fi
fi
if [ -n "$missing" ]; then
	say "Missing:$missing"
	if [ -z "$skip_checks" ]; then
		say ""
		die "install those (the lines above are the commands), then run this again; or pass --skip-checks"
	fi
	say "(--skip-checks: going on)"
else
	say "tmux, git and Docker are there."
fi
if [ "$os" = linux ]; then
	say "Note: on Linux the container sandbox is not built yet, so agents in containers and the main session can't start here; the rest works (docs/install.md, \"Linux\")."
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

fetch() { # fetch NAME
	curl -fsSL --retry 3 -o "$TMP/$1" "$BASE/$1" ||
		die "could not download $BASE/$1: no release yet, or $REPO's releases are not public (installs download without a token; docs/install.md, \"Private repository\")"
}

step "Downloading from $BASE"
fetch SHA256SUMS
line=$(grep -E "  switchboard-[0-9A-Za-z.+_-]+-$os-$arch\.tar\.gz\$" "$TMP/SHA256SUMS" | head -n 1) ||
	die "SHA256SUMS lists no build for $os/$arch"
want=${line%%  *} file=${line#*  }
case $file in */*|..*) die "SHA256SUMS names a strange file: $file" ;; esac
rel=${file#switchboard-} rel=${rel%-"$os"-"$arch".tar.gz}
fetch "$file"
got=$(sha256 "$TMP/$file")
[ "$got" = "$want" ] || die "$file: checksum $got, SHA256SUMS says $want: not installed"
say "$file: checksum OK"

# The signature of SHA256SUMS, with the Switchboard release key: OpenSSL 3 can check an
# ed25519 signature; LibreSSL (macOS's openssl) can't, and then the
# checksum over HTTPS is what there is. The server's own updates are
# always checked against the key.
signed=""
if curl -fsSL -o "$TMP/SHA256SUMS.sig" "$BASE/SHA256SUMS.sig" 2>/dev/null; then
	for o in openssl /opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl; do
		command -v "$o" >/dev/null 2>&1 || continue
		"$o" version 2>/dev/null | grep -q '^OpenSSL [3-9]' || continue
		# An ed25519 SubjectPublicKeyInfo: a fixed 12-byte prefix, then the key.
		{ printf '\060\052\060\005\006\003\053\145\160\003\041\000'; printf '%s' "$PUBKEY" | "$o" base64 -d -A; } > "$TMP/pub.der"
		"$o" pkey -pubin -inform DER -in "$TMP/pub.der" -out "$TMP/pub.pem" 2>/dev/null || break
		tr -d '\n' < "$TMP/SHA256SUMS.sig" | "$o" base64 -d -A > "$TMP/sig.bin"
		if "$o" pkeyutl -verify -pubin -inkey "$TMP/pub.pem" -rawin -in "$TMP/SHA256SUMS" -sigfile "$TMP/sig.bin" >/dev/null 2>&1; then
			signed=1
			say "SHA256SUMS: signature OK (the Switchboard release key)"
		else
			die "SHA256SUMS: the signature does not verify with the Switchboard release key: not installed"
		fi
		break
	done
fi
[ -n "$signed" ] || say "SHA256SUMS: signature not checked here (needs OpenSSL 3); the checksum is"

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

if [ -n "$no_service" ]; then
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
