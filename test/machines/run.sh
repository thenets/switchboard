#!/bin/sh
# The remote-machines scenarios (docs/machines.md §10) against two machine
# containers on a private, internal Docker network. Nothing is published to
# this computer or the LAN; the live server, its state and its tmux socket
# are never touched. Test keys are made here, in test/machines/.build.
# The containers and the network are removed at the end; images stay.
#
#   test/machines/run.sh [-test.run Pattern]
set -eu
cd "$(dirname "$0")/../.."
NET=sb-machines-net
BUILD=test/machines/.build
CTX=$BUILD/itest
ARCH=$(docker info --format '{{.Architecture}}' | sed 's/aarch64/arm64/; s/x86_64/amd64/')

cleanup() {
  docker rm -f sb-itest-runner sb-machine-a sb-machine-b >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
cleanup

mkdir -p "$CTX/keys" "$CTX/agents"
for k in id_ed25519 default_ed25519; do
  [ -f "$CTX/keys/$k" ] || ssh-keygen -q -t ed25519 -N '' -C "sb-itest-$k" -f "$CTX/keys/$k"
done
for v in 1 2; do
  make -s sb-node VERSION="itest-$v" SB_NODE_DIR="$CTX/v$v/share/switchboard/sb-node" >/dev/null
  GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go build -ldflags "-X switchboard/internal/node.Version=itest-$v" \
    -o "$CTX/v$v/bin/switchboard" ./cmd/switchboard
done
GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go test -c -tags machines -o "$CTX/machines.test" ./internal/machines/itest
cp test/machines/fake.toml "$CTX/agents/"
cp test/machines/ssh_config "$CTX/ssh_config"

docker build -q -t sb-machine:test -f test/machines/Dockerfile.machine test/machines >/dev/null
docker build -q -t sb-itest-runner:test -f test/machines/Dockerfile.runner "$BUILD" >/dev/null
docker network create --internal "$NET" >/dev/null
docker run -d --name sb-machine-a --hostname sb-machine-a --network "$NET" \
  -e SB_USER=dev -e SB_HARNESS=1 -e "SB_PUBKEY=$(cat "$CTX/keys/id_ed25519.pub")" sb-machine:test >/dev/null
docker run -d --name sb-machine-b --hostname sb-machine-b --network "$NET" \
  -e SB_USER=root -e SB_HARNESS=0 -e "SB_PUBKEY=$(cat "$CTX/keys/default_ed25519.pub")" sb-machine:test >/dev/null
docker run --name sb-itest-runner --network "$NET" -v /var/run/docker.sock:/var/run/docker.sock \
  -e SB_ITEST_NET="$NET" sb-itest-runner:test "$@"
