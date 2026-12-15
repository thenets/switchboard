# Testing agent interactions

Run `make interaction-test` before shipping changes to Main, channel conversations,
worker routing, approvals or spoken replies. It runs the Main JavaScript tests
and focused Go tests, skipping live harness and provider tests even on a host
with credentials. The Go replays also run in `make test` and under the race
detector in `make ci`. Use Go and Node with dependencies already installed.

## What the tests exercise

Each [conversation](../internal/server/testdata/interactions/) starts on a new
server with temporary state. An authenticated request goes through the phone's
channel endpoint. The real Claude SDK builds the request. An in-memory HTTP
transport supplies the scripted assistant response. Switchboard executes tools
against test state and sends results back through the same SDK loop. No model
or external tool service receives these conversations.

| Risk | Scenario or adjacent check | Required outcome |
| --- | --- | --- |
| A request to consult a worker becomes an idle status report | harness, ambiguity | Only a reviewable objective or a clarification. A bare yes never delivers work. |
| An independent turn disrupts active work | busy | Status, draft and social turns stay independent. A call can end while work continues. |
| An unexpected tool call triggers another action | tool-boundary, busy | Return a tool error. No handoff after discovery and no duplicate draft. |
| A bug report becomes speech or a duplicate report | diagnostics, receipt scope | Suppress the marker and bind the receipt to the recorded turn and device. |
| A provider outage poisons later turns | recovery | Report one failure and accept the next request in the selected language. |
| Main mistakes a private chat for a delayed result | failed dispatch, Main reconnect | Preserve the failed task and its ID. Keep the private chat out of Main events, history and reconnect notices. |
| An old approval is reused | Main assignment, MCP restart, delegation receipt | Recheck the target and grant. Require proof of delivery. |

Some host isolation checks require macOS. The fixture suite runs on Linux too.
The replays verify orchestration, language selection in requests and processing
of known responses. They cannot measure how often a live model follows
instructions. Microphone routing, recognition and actual audio still need
[device checks](manual-checklist/composer.md).

## Turn a failure into a regression

1. Read the private report locally and identify the first wrong transition.
   Replace real text with a minimal synthetic equivalent. Preserve the actor,
   channel scope, timing order, relevant prior turn and worker state. Never
   copy tokens, user transcripts, audio, internal issue details or raw logs.
2. Add a JSON file under `internal/server/testdata/interactions`. Start with
   the closest scenario. Each file supplies a language and ordered turns.
   Set `busy` to seed unrelated work. Turns default to voice. Set `chat` for text.
3. Script one round per expected provider request. Use `tool` and `input` for
   a tool call, `text` and optional `spoken` for a reply, or `failure` for an
   outage. Use `resultContains` and `toolError` to check what the next request
   returns to the model. Omit rounds for a local reply. Any extra or missing
   provider request fails the test.
4. Specify the expected chat reply, speech, review objective and cumulative
   counts of cards, drafts and reports. Zero is the default. Check a neighboring
   unsafe or ambiguous case. For timing, cross-device, restart or Main behavior,
   use a Go test alongside `agent_interactions_test.go` with explicit events.
5. Observe the expected failure before changing production code. Rerun the same
   command after the fix, keep the fixture and run the full interaction target.
   Record the assertion and both results. Do not regenerate expectations from
   the implementation.

Run one replay or stress the suite with shuffled execution order.

```sh
go test -count=1 -v ./internal/server -run '^TestAgentInteractionReplay$/^harness$'
go test -race -shuffle=on -count=3 ./internal/server -run '^TestAgentInteraction'
```
