# Live task chat on the iOS simulator

Use a fresh or unpaired simulator. From the repository root, run:

```sh
test/tasks/run.sh <simulator-udid> <new-result-directory>
```

The script requires Xcode, XcodeGen, Go, tmux, jq, and Python 3. It builds the simulator app and starts a Switchboard server with its own state, TLS key, tmux socket, project, and loopback port. It creates two tasks on one channel and issues a one-time owner pairing link for XCTest.

The script uses a fixture for the OpenCode 2.5.1 HTTP/SSE API. The app, Switchboard server, structured adapter, and `sb-relay` are the same binaries and communication paths used by a live worker. The fixture reports a long-running command, asks permission for two fixed project-local commands, and executes each write only when `sb-relay` returns `once` for that request. It uses no model provider or account.

`LiveTaskChat.mp4` records the whole simulator run. `LiveTaskChat.xcresult` includes screenshots of the running tool, its output, Markdown, both inline decisions, and the channel transcript. The script checks the marker files, exact decisions, and shared worker ID. It records the simulator and app version, server build, and delivery evidence beside the result, then shuts down the test server and tmux socket.
