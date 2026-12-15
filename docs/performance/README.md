# Structured session performance

Use the same generated journal to compare the Go server, Swift model and both SwiftUI readers. No live worker, paired server, recorded conversation or audio is needed. Generate inputs before timing a run.

| Profile | History operations | Items | Reconnect after | Folded JSON (approx.) |
| --- | ---: | ---: | ---: | ---: |
| small | 300 | 30 | 100 | 38 kB |
| representative | 3,000 | 300 | 1,000 | 233 kB |
| large | 15,000 | 1,500 | 13,000 | 1.17 MB |
| stress | 50,000 | 5,000 | 48,000 | 3.88 MB |

The generator uses fixed IDs, text and timestamps. Each 100-operation turn includes small text deltas, nested agents, tool output and state transitions. Every tenth turn starting at turn one includes a larger tool result. Each fixture includes an initial snapshot, the replay to the history boundary, the reference snapshot at that boundary, a further 100 live operations and the expected final snapshot. No random seed is required. Generated JSON lives under the ignored directory `ios/build/sessionperf/`.

## Running the suite

```sh
make perf-check
make perf-go PERF_COUNT=5
make perf-fixtures
make perf-ios IOS_SIM=sb-backlog-check
make perf-ios-ui IOS_SIM=sb-backlog-check
```

Use the name of an installed simulator in place of `sb-backlog-check` or pass `PERF_DESTINATION='platform=iOS Simulator,id=…'`. The iOS targets generate fixtures, regenerate the Xcode project and opt in to copying fixtures into a Debug app. Run them sequentially. For a dedicated test phone use `make perf-device IOS_DEVICE=… IOS_TEAM_ID=…`. This installs a development build under the Switchboard app identifier and can replace an installed build.

The large UI profile also pauses replay after the first batch in a dedicated
test. It checks that Back works while the session cursor is below the replay
boundary, then checks that the task composer accepts input before the cursor
reaches that boundary. The existing unpaused tests measure catch-up and live
streaming on both pages.

For a transport comparison, serve each generated fixture's `snapshot` object
at `/snapshots/representative` and `/snapshots/stress` on a loopback HTTPS
server. Run `NativeTranscriptSyncTests/testStreamedSnapshotsAgainstPinnedHTTPSFixture`
with `TEST_RUNNER_SB_SNAPSHOT_FIXTURE_URL` and
`TEST_RUNNER_SB_SNAPSHOT_FIXTURE_PIN` set to that server. The test sends the
bearer token `fixture`, checks decoded equality and reports the median of
five whole-body and incremental reads.

For comparisons, use the same machine, profile, simulator runtime or physical phone, OS, build configuration and toolchain. Record the revision and working tree changes. Warm up once and repeat runs with power and thermal conditions held steady. Compare medians and inspect unusual runs in the Xcode test results under `ios/build/PerfDerivedData/Logs/Test`. Use Instruments on a physical iPhone to inspect the main thread, animation hitches and allocations during a reconnect, including while typing and scrolling. After closing a page, distinguish the full transcript kept by NativeCache from allocations that keep growing on subsequent visits.

## Interpreting results

Run `make perf-ios-ui PERF_PROFILE=stress IOS_SIM=sb-backlog-check` to exercise a long session. The bidirectional scrolling test checks that the session view supplies at most 48 rows to SwiftUI, moves through history in both directions and returns to the latest output. The full transcript stays in the local cache. The row limit measures UI work, not total memory use.

The Go journal benchmarks isolate snapshot and replay work from HTTP serialization. Compare the cost of a short tail at different history sizes and examine append latency while a reader is active. The transport tests measure encoded application data. HTTP headers, TLS and mobile network latency are outside the payload count. The separate EventsReconnect benchmark includes a local WebSocket upgrade and decoding of synthetic task events. It uses a temporary event log. These events have their own cursor and cannot be recovered by fetching a session snapshot.

Count transcript publications separately from wire records and rendered frames. A snapshot instruction adds a control record and an HTTP request. Only the returned snapshot should cause a transcript replacement. A fast result is invalid if the sequence, item ordering or folded content differs from the reference.

The Forgejo Docker job runs Go tests via `make ci` on pushes to main. Use deterministic correctness and size limits for that runner. Timing, allocation and memory measurements are diagnostic until repeated runs on a pinned machine establish their variance. The Docker job cannot run XCTest.

Run `make perf-report` for a shorter comparison of both wire formats on the current server. The UI target accepts `PERF_PROFILE=small|representative|large|stress` and `PERF_LEGACY=1` to emulate an old server on the current client. That switch does not restore historical app code. Use a saved baseline build for a client comparison.

## Initial measurements

Measured on an Apple M5 Pro, Darwin 27.2.0, Go 1.27.2, starting at f034c37 with unrelated working-tree changes. The original server files were captured before editing and run with a Go overlay. The baseline used three runs of three iterations and the updated server used three runs of five. These are local HTTP body bytes including SSE comments and delimiters plus the actual response from `/items` when requested. The frame count omits the HTTP snapshot itself.

| History | Missing | Original frames | Updated frames | Original bytes | Updated bytes | Updated strategy |
| ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 3,000 | 100 | 100 | 1 | 18,715 | 18,068 | batch |
| 3,000 | 2,000 | 2,000 | 1 | 417,277 | 233,080 | snapshot |
| 15,000 | 2,000 | 2,000 | 16 | 419,497 | 406,377 | batches |
| 50,000 | 2,000 | 2,000 | 16 | 419,497 | 406,377 | batches |
| 50,000 | 50,000 | 50,000 | 1 | 10,474,819 | 3,884,662 | snapshot |

The representative reconnect saved 44% of bytes. In the larger histories fetching the full transcript for that same gap would increase traffic. This is the reason to keep replay for gaps up to a quarter of stored history. The measured server and local reader together took approximately 2 ms for the representative case in both versions. The independent 2,000-event WebSocket run took about 12 ms locally. Neither result predicts frame times on the phone.

The HTTP regression test requires an unchanged 0- or 10-operation replay, at most 10 events for 100 missing operations, and one hint plus a snapshot totaling at most 90% of legacy bytes for the representative 2,000-operation gap. The journal test allows at most eight allocations to subscribe at the head at any fixture size. The tests also check cursor continuity and reference payloads.

## iOS comparison

The simulator runs used Xcode 27.2 (27B52), Debug, iPhone 17 Pro on iOS 27.0. The saved baseline app used the original readers with measurement hooks. The UI harness supplies local responses and SSE payloads in process. It opens the production pages with the initial snapshot and a simulated gap, then releases live operations in stages. This makes reconnect timing repeatable without a network or a real worker. It also means the cold scenario includes both an initial snapshot and a catch-up. An up-to-date server snapshot on a real cold open could need only the initial publication.

In the original model benchmark, decoding a 300-item snapshot took 14.30 ms and folding it took 0.09 ms. Decoding 2,000 replay ops took 20.41 ms and folding them took 1.46 ms. Converting 300 stored JSON items to typed items took 3.90 ms and building rows another 0.73 ms. At 5,000 items those last two steps took 63.20 and 11.74 ms respectively (five-sample medians after warm-up). The session reader now prepares rows off the main actor and reuses decoded items when their stored JSON is unchanged. The task reader projects each worker's turns once per accepted frame.

The UI log's `elapsedMS` includes XCUITest gestures, waits for application idleness and accessibility queries. Compare publication counts first. `renders` counts observed SwiftUI state changes, not GPU frames. `ui.hitches` counts display-link gaps longer than 25 ms while the app is active. `ui.peakBytes` is sampled process footprint. It includes the synthetic transport and fixture. A cold result ends at the first verified latest turn. Counters on later phases are cumulative within that launch.

Representative cold-open observations from individual simulator runs follow. The session page also needed an adjustment to distinguish user scrolling from lazy row layout. The original session run subsequently failed the scroll-back check. The updated session run passed it. The task run passed in both versions.

| Metric | Session before | Session after | Task before | Task after |
| --- | ---: | ---: | ---: | ---: |
| Final history cursor | 3,000 | 3,000 | 3,000 | 3,000 |
| Transcript publications, including initial snapshot | 2,001 | 2 | 2,001 | 2 |
| Observed state changes | 1,411 | 2 | 380 | 2 |
| Items submitted for typed decoding | 302,186 | 300 | 30,498 | 54 |
| Task turn mappings | — | — | 2,001 | 2 |
| XCUITest elapsed time | 22.20 s | 3.31 s | 9.99 s | 4.84 s |
| Display-link gaps over 25 ms | 297 | 8 | 82 | 16 |
| Sampled peak footprint | 63.3 MB | 65.5 MB | 116.8 MB | 113.7 MB |

The session sample used about 2 MB more memory at peak. The app now keeps prepared rows alongside its transcript. The peak also includes the test harness. Use repeated switches and Instruments to isolate retained allocations before setting a memory limit. The timing samples include simulator contention and automation overhead and are not a physical-device latency budget.

The dedicated Swift suite also forces batch replay through the incremental SSE parser and synchronization actor, including a heartbeat followed by 100 live operations. It compares every publication boundary and both folded transcripts to the Go fixture. The representative forced replay uses 16 batches and ends at 117 publications including the initial snapshot and live suffix. This exercises recovery independently of the default snapshot strategy.

With `PERF_PROFILE=large`, both pages reached 15,000 in 17 publications (the initial snapshot and 16 batches), received live output, replayed 15 missed operations across backgrounding and reached 15,100 while scrolled back. Reopening the cached session requested 15,100 and did not publish old output again. Use `make perf-ios-ui PERF_PROFILE=large PERF_CYCLES=4 IOS_SIM=sb-backlog-check` to also run 20 opens across five sessions and capture footprint after each pass.

On a separate iOS 27.0 simulator (`sb-sim-fail`) the four-pass large run passed in 74.6 seconds. The sampled footprint started at 39.0 MB and ended successive passes at 84.0, 85.5, 86.0 and 85.6 MB. The first pass submitted 7,635 item decodes and 85 row builds. Neither count increased on the next 15 opens. The run still recorded a maximum display-link gap of 2.44 seconds. Check navigation on a physical device before treating this as a responsiveness guarantee. This test covers reuse of five cached sessions. It does not establish a bound on memory as the number of distinct sessions grows.

After switching the snapshot reader to incremental decoding, the unpaused
large simulator scenarios again published 17 times by cursor 15,000 and
reached 15,100 after replaying the background gap and receiving live output.
The first usable transcript took 6.88 seconds in the session scenario and
5.86 seconds in the task scenario, including XCUITest gestures and waits. The
respective maximum display-link gaps sampled by that point were 1.12 and
0.57 seconds on a host running concurrent builds. These samples describe the
simulator run and cannot establish a physical iPhone responsiveness budget.

With the current file-backed reader on optimized macOS Swift, a pinned
loopback HTTPS comparison produced identical decoded snapshots. Across three
measured reads after warm-up, median whole-body and bounded-read times were
17.8 and 21.0 ms for the 300-item representative snapshot and 193.2 and
241.8 ms for the 5,000-item stress snapshot. The bounded reader trades a
temporary file transfer and incremental decoding for a smaller encoded
buffer in memory.
