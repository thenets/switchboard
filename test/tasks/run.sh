#!/usr/bin/env bash
# Run from a Mac with Xcode, a fresh iOS simulator, Go, tmux, jq and Python 3.
set -euo pipefail
if [[ $# != 2 ]]; then
    echo "usage: $0 FRESH_SIMULATOR_UDID RESULT_DIRECTORY" >&2
    exit 2
fi
simulator=$1
mkdir -p "$2"
results=$(cd "$2" && pwd)
cd "$(dirname "$0")/../.."
fixture=$(pwd)/test/tasks
scratch=$(mktemp -d /tmp/switchboard-tasks.XXXXXX)
socket=$(basename "$scratch")
server_pid=
video_pid=
stop_video() {
    if [[ -n "$video_pid" ]]; then
        kill -INT "$video_pid" 2>/dev/null || true
        wait "$video_pid" 2>/dev/null || true
        video_pid=
    fi
}
cleanup() {
    stop_video
    if [[ -n "$server_pid" ]]; then
        kill "$server_pid" 2>/dev/null || true
        wait "$server_pid" 2>/dev/null || true
    fi
    tmux -L "$socket" kill-server 2>/dev/null || true
    if [[ -f "$scratch/server.log" ]]; then
        cp "$scratch/server.log" "$results/server.log"
    fi
    rm -rf "$scratch"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

make ios-project
xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme SwitchboardUI -configuration Debug \
    -destination "id=$simulator" -parallel-testing-enabled NO -derivedDataPath "$results/build" \
    build-for-testing
app_info="$results/build/Build/Products/Debug-iphonesimulator/Switchboard.app/Info.plist"
xcrun simctl list devices -j | jq -e --arg id "$simulator" \
    --arg version "$(plutil -extract CFBundleShortVersionString raw "$app_info")" \
    --arg build "$(plutil -extract CFBundleVersion raw "$app_info")" \
    '.devices | to_entries[] | .key as $runtime | .value[] | select(.udid == $id) |
    {name, udid, deviceTypeIdentifier, runtime: $runtime, app_version: $version, app_build: $build}' \
    > "$results/simulator.json"
xcrun simctl bootstatus "$simulator" -b > /dev/null

mkdir -p "$scratch/bin" "$scratch/agents" "$scratch/project"
version=$(git describe --always --dirty)
build=$(git rev-list --count HEAD)
commit=$(git rev-parse HEAD)
ldflags="-X switchboard/internal/version.Version=dev-$version -X switchboard/internal/version.build=$build -X switchboard/internal/version.Commit=$commit"
go build -ldflags "$ldflags" -o "$scratch/bin/switchboard" ./cmd/switchboard
go build -ldflags "$ldflags" -o "$scratch/bin/sb-relay" ./cmd/sb-relay
port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
address="127.0.0.1:$port"
url="https://$address"
client_config="$scratch/config/switchboard/client.json"

# Keep the entire server and worker off the normal configuration and service paths.
env -i PATH="$fixture:$PATH" XDG_CONFIG_HOME="$scratch/config" XDG_STATE_HOME="$scratch/state" \
    XDG_DATA_HOME="$scratch/data" XDG_CACHE_HOME="$scratch/cache" \
    "$scratch/bin/switchboard" serve --addr "$address" --lan=false --no-sandbox \
    --state "$scratch/state" --client-config "$client_config" --agents "$scratch/agents" \
    --channels-dir "$scratch/channels" --sb-node-dir "$scratch/sb-node" --tmux-socket "$socket" \
    --log - > "$scratch/server.log" 2>&1 &
server_pid=$!
ready=false
for _ in {1..100}; do
    if curl --silent --fail --insecure --noproxy '*' --max-time 1 "$url/health" > /dev/null; then
        ready=true
        break
    fi
    if ! kill -0 "$server_pid" 2>/dev/null; then break; fi
    sleep 0.1
done
if [[ $ready != true ]]; then
    echo "Disposable server did not become healthy. See $results/server.log." >&2
    exit 1
fi

# This owner token and the self-signed TLS endpoint belong only to the loopback test process.
api() {
    curl --silent --show-error --fail-with-body --insecure --noproxy '*' \
        -H "Authorization: Bearer $(jq -er '.token' "$client_config")" \
        -H 'Content-Type: application/json' "$@"
}
api "$url/version" | tee "$results/server-version.json"
api -X PUT "$url/settings" -d '{"isolation":"host"}' | jq -e '.isolation == "host"' > /dev/null
channel=$(api "$url/channels" -d "$(jq -nc --arg folder "$scratch/project" \
    '{name:"task-fixture", agent:"opencode", folder:$folder}')" | jq -er '.id')
plan() {
    api "$url/plans" -d "$(jq -nc --arg channel "$channel" --arg title "$1" \
        '{channel:$channel, title:$title}')" | jq -er '.id'
}
alpha=$(plan 'Alpha task')
beta=$(plan 'Beta task')
pair=$(env -i XDG_CONFIG_HOME="$scratch/config" "$scratch/bin/switchboard" pair --url "$url" --name 'Task simulator' |
    sed -n 's/^  \(switchboard:\/\/pair.*\)/\1/p')
[[ -n "$pair" ]]

xcrun simctl io "$simulator" recordVideo --codec=h264 "$results/LiveTaskChat.mp4" &
video_pid=$!
TEST_RUNNER_SB_PAIR_LINK="$pair" TEST_RUNNER_SB_TASK_ALPHA="$alpha" TEST_RUNNER_SB_TASK_BETA="$beta" \
    xcodebuild -quiet -project ios/Switchboard.xcodeproj -scheme SwitchboardUI -configuration Debug \
    -destination "id=$simulator" -parallel-testing-enabled NO -derivedDataPath "$results/build" \
    -resultBundlePath "$results/LiveTaskChat.xcresult" \
    -only-testing:SwitchboardUITests/LiveTaskChatUITests test-without-building
stop_video
[[ -s "$results/LiveTaskChat.mp4" ]]

# Verify the effects on disk, the exact request received by OpenCode, and the shared delivery.
[[ $(cat "$scratch/project/alpha-marker") == allowed ]]
[[ ! -e "$scratch/project/beta-marker" ]]
jq -es '. == [{"request":"request-allow","decision":"once"},{"request":"request-deny","decision":"reject"}]' \
    "$scratch/project/permission-results.jsonl" > /dev/null
jq -s '.' "$scratch/project/permission-results.jsonl" > "$results/permission-results.json"
api "$url/plans/$alpha/messages" > "$results/alpha-deliveries.json"
api "$url/plans/$beta/messages" > "$results/beta-deliveries.json"
jq -es 'map(length) == [2, 1] and (add | all(.status == "done" and (.session | length > 0))) and
    (add | map(.session) | unique | length == 1)' "$results/alpha-deliveries.json" "$results/beta-deliveries.json" > /dev/null
worker=$(jq -er '.[0].session' "$results/alpha-deliveries.json")
api "$url/sessions/$worker" | jq -e 'select(.mode == "structured" and .harness == "opencode" and
    .harness_version == "2.5.1-fixture") | {id, mode, harness, harness_version}' | tee "$results/worker.json"
printf '\nAlpha marker written, beta marker absent, exact decisions reached the same worker.\n'
