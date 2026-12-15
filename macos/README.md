# Switchboard for macOS

A read-only SwiftUI monitor for the current Mac user. Requires macOS 14 or newer and a Swift toolchain. From the repository root, run

```sh
macos/build-app.sh
open macos/.build/Switchboard.app
swift test --package-path macos
```

Sessions refresh every three seconds. Switchboard channels take precedence over Git roots and working directories. The app checks the default local registry and live panes on the Switchboard tmux socket. A server is optional for independent sessions.

Select a session for its recent conversation. Expand a tool to inspect its input and result. The info button shows the directory, process and timestamps. The app polls the selected transcript every two seconds. Messages and tool output may contain sensitive material.

- Managed sessions use Switchboard's structured item journal.
- Claude Code uses per-process metadata and the matching project transcript under `~/.claude`.
- Codex uses open rollout files. A shared server can hold several threads open, including idle ones. A CLI without an open rollout can appear with unknown status.
- Standalone OpenCode uses the local v2 database in read-only mode when the process specifies a session ID with `-s` or `--session`. Other OpenCode processes have process-level details only.

The timeline shows up to 150 recent entries from the last 4 MiB of a JSONL file or 150 recent OpenCode messages. Tool inputs and results display up to 16,000 characters each. The app omits reasoning records and does not send input to agents.
