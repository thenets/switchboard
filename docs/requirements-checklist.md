# Requirements checklist (audit of 2026-12-12)

This list covers everything Luiz asked for in this conversation, checked
against the code, the tests and the iPhone build. Main is at 6253010, and
that build is installed on the iPhone.

Status:
- **Done** means there is evidence in the code or a test.
- **Partial** means some of it is there.
- **Missing** means it isn't built.
- **Decision** means it waits on Luiz.
- **In progress** means an agent is working on it now and nothing is merged.

## Server
| # | Item | Status | Evidence / gap |
|---|---|---|---|
| S1 | Main session runs on Sonnet with Luiz's API key | Done | `containers/main/main.mjs:29` (`claude-sonnet-5-5`); the key is read from the mounted file at `:197`. The key file is stored (107 bytes; the value was never read). |
| S2 | Main restarted with the channel tools | Done | The main session s58c0f3 is idle. The tools `list_channels`, `create_channel`, `send_to_channel` and the schedule tools are at `main.mjs:94–138`. It answered "There are no channels right now." |
| S3 | Reachable over Tailscale and the LAN, never the public internet | Done | `serve --lan` listens on loopback, the LAN and the tailnet (127.0.0.1, 192.168.50.16, 100.80.0.7), chosen by interface class and followed as they change; never the Docker VM bridge (192.168.64.1) or a public address. Every request from outside loopback/LAN/tailnet gets 403 (`internal/server/netclass.go`, `listeners.go`; docs/production.md step 5). |
| S4 | AirDrop inbox | Done | The launchd job `org.thenets.airdrop-inbox` runs `tools/airdrop-inbox`. `inbox/` is git-ignored, and the reference video arrived through it. AirDrop from the iPhone failed once earlier: screenshots of the terminal bugs never came through. |
| S5 | The main session can close sessions, but only with Luiz's confirmation: one per session (five closes, five cards), answered by a tap (Allow / Not now) or by saying "allow", decided by the server from his own voice message, never by the model | Done (built; live after the main image rebuild and restarts) | `internal/server/stop.go` (`POST /sessions/{id}/stop-request`, approve/deny `?prompt=stop`, `IsVoiceApproval`); `stop_worker` in `containers/main/main.mjs`; the cards in `ios/Sources/ChatScreen.swift` and `SessionView.swift`; tests in `internal/server/stop_test.go` and `ios/Tests/StopRequestsTests.swift`; rule in `docs/contract.md` "Closing sessions" and "Voice approval" |
| S6 | The main session can rename channels, close and cancel them, and do what else Luiz can do that is safe for it: direct for its own pending requests and harmless, reversible changes (rename a channel or a worker, set a topic, re-open a channel, withdraw its pending channel or start, resume a schedule it paused); one confirmation card each, Allow / Not now or a spoken "allow", for closing, deleting or stopping a channel, cancelling a task and removing a schedule; owner-only powers stay his | Done (built; live after the main image rebuild, a server restart and an app install) | Audit table in `docs/contract.md` "What the main session can do"; `internal/server/actions.go` (`POST /requests`, `/requests/{id}/approve|deny|withdraw`, channel rename/topic/withdraw, session withdraw, task cancel), voice approval in `stop.go`; tools in `containers/main/main.mjs`; CLI `request`, `requests`, `channel rename|topic|withdraw`, `rename`, `withdraw`, `cancel`; cards in `ios/Sources/ChatScreen.swift` and `StopRequests.swift`; tests in `internal/server/actions_test.go` and `ios/Tests/StopRequestsTests.swift`; manual steps in `docs/manual-checklist/chat.md` |

## Voice
| # | Item | Status | Evidence / gap |
|---|---|---|---|
| V1 | Voice conversation in the chat input bar, not a call screen | Done | `ios/Sources/VoiceMode.swift`; CallView was deleted; VoiceModeUITests passed 2/2 (ef844e1). |
| V2 | Partial text fills the field; recording and "thinking" states are visible | Done | ScriptEar sends partials word by word; the composer shows each state. |
| V3 | Dictation with "okay send" | Done | `Composer.swift:443`. |
| V4 | The orb and waveform follow the real voice | In progress | Functional plan #11, in the fn-app worktree. The level is faked today. |
| V5 | While voice is on, every screen except the main chat shows a "Voice mode is active" row (pill, mic, red ×) above the top bar, and voice keeps running across tabs | Missing (queued) | Source: `inbox/Screenshot 2026-12-12 at 04.19.59.png`. Being added to composer.md and navigation.md; built after the fn-app voice work lands, because both change VoiceMode.swift. |
| V6 | Saying bye ends the voice conversation with a goodbye line that knows Luiz's name (a profile: name, "call me", pronunciation, language) and what is still running, waiting, due or out of reach; decided by the server from his words, never by a model; typed "bye" is ordinary | Done (built; live after the server and app are updated, the main image rebuilt, and the profile set) | `internal/server/profile.go` (`GET/POST /profile`, `switchboard profile`), `internal/server/goodbye.go` (`IsVoiceGoodbye`, Haiku line with template fallback, `voice.end`); `containers/main/main.mjs` (`get_profile`, profile in its prompt, goodbye as a note); `ios/Sources/ProfileScreen.swift`, `Call.swift`, `CallLine.swift`, `VoiceMode.swift`; tests `goodbye_test.go`, `profile_test.go`, `goodbye_live_test.go` (3/3 lines fit, 0.5–0.7 s), `ios/Tests/CallTests.swift` (GoodbyeCallTests), `ProfileTests.swift`; rules in `docs/contract.md` "Profile" and "Voice goodbye", behaviour in `docs/voice-call.md` |

## Floating worker cards and the terminal page
| # | Item | Status | Evidence / gap |
|---|---|---|---|
| F1 | Drag the card from anywhere | Done | A high-priority DragGesture (b85a730). FloatingUITests passed 4/4. |
| F2 | Snap to an edge and tuck into a strip | Done | `FloatLayout.settle` (b85a730). |
| F3 | Round 44 pt arrows centred on each side | Done | `Floating.swift:394`, `:492`. |
| F4 | The card shows only the title, no agent name | Done | 616753a. |
| T1 | The terminal is resized by the server to fit the phone | Done | `POST /sessions/{id}/size`; `internal/server/size_test.go`. |
| T2 | A key bar and a keyboard on the terminal page | Done | `Floating.swift:787`, `:889`. |
| T3 | Swipe to scroll back | Done | `POST /sessions/{id}/scroll`; `Floating.swift:881`. |
| T4 | No scroll bar | Partial | `Floating.swift:851` hides it only on the alternate screen (full-screen TUIs); otherwise it is automatic. Checked on the simulator only, not on the iPhone. |

## Session titles
| # | Item | Status | Evidence / gap |
|---|---|---|---|
| H1 | Haiku titles, refreshed every 3 finished tasks | Done | `internal/server/titles.go:23` (TitleEvery=3, claude-haiku-5-5); titles_test.go. Live example: "Sentry-backed Logrus logger". |
| H2 | A manual rename is never overwritten by Haiku | Done | `title_set`, including a title check already in flight; a race test (24e32ca). |
| H3 | "Name it for me" | Done | `Rename.swift:28`; RenameUITests passed 2/2. |

## TN-484 channels and tasks
Server: af1ab26. The design is in `docs/channels.md`.

| # | Item | Status | Evidence / gap |
|---|---|---|---|
| C1 | Main plus one level of sub-channels | Partial | Done on the server (`channels.go`, tests). **Creating a channel from the app is missing**: "+ New channel" does nothing (functional plan #2, waiting on Luiz). |
| C2 | Each channel has its own queue, sessions, schedules and repo copy | Done | A local clone on branch `sb/<name>` instead of a worktree, as agreed in the ticket comment. |
| C3 | Continue or new session, default Automatic | Partial | The server has `auto`/`continue`/`new` (`channels.go:60`). **The new UI has no setting to choose it.** |
| C4 | Shows busy and progress, with a Stop button | Partial | The new chat shows "Working…" with a spinner. **The Stop button and the elapsed time exist only in the old ChannelView (`Channels.swift:351`), which the new UI no longer reaches.** The video shows no Stop button or run time, so this waits on Luiz. |
| C5 | Read-only sub-channel status for main | Done | The server enforces it by caller role; a summary of up to 140 characters. |
| C6 | Task list per channel; main shows them all | Partial | The Tasks tab has the "All channels" filter, but sample tasks always appear among the real ones (functional plan #1, in progress). |
| C7 | Recurring-task safeguards | Done (server) | Retries with backoff; skip if still running; a fresh session per run; auto-pause after 3 failures, and main tells Luiz (`schedules.go:294`, `main.mjs:259`); a wall-clock limit instead of a token budget; "check what it already did" (`schedules.go:282`). **Pause and resume in the new UI are missing**: the controls exist only in the old view (functional plan #6). |
| C8 | Permission cards that don't block other work | Partial | Waiting blocks nothing, and the card in the chat has Approve and Deny. **The summary on the card is missing** (functional plan #12). |
| C9 | Main says where it put each task it routes | Done | The main prompt (`main.mjs:160`) and the task's `Route` field. |
| C10 | Linear ticket updated | Done | Comment of 04:00 on TN-484. The ticket's status is still Backlog. |
| C11 | Approve a channel that main created, and merge a channel | Partial | **Approval is built** (6c2dc12): a "New channel #x?" needs row, card and "Create it / Not yet" chips in the main chat, the video's own pattern. Checked by a build only; it hasn't been tried live. **Merging** isn't shown in the video, so it waits on Luiz. |
| C12 | Task groups across projects; routing from connectors | Missing | TN-484 follow-ups. |
| C13 | "+ New channel" form (decided by Luiz: a medium/large sheet with name, folder picked on a pushed screen, and agent) | Done (merged to main; iPhone check pending) | Built on branch `new-channel`, now merged: `ios/Sources/NewChannel.swift`, the sidebar's `newChannelRow`, and a new `GET /folders` on the server (`internal/server/folders.go`, folders_test.go; with the sandbox it lists only folders inside ~/projects). Live name check, server errors under their field, a typed path when the server can't list folders. NewChannelUITests passed against a scratch test server on :7417 with the new build (it created `ui-test-<random>`, then archived and deleted it) and with the old build (the picker's 404 state). Not tried on the live server or the iPhone. Design: `docs/design/sessions.md` §6b. |

## The video UI copy
| # | Item | Status | Evidence / gap |
|---|---|---|---|
| U1 | UI copied from the video with Switchboard branding | Done | 6253010 is on main and installed on the iPhone; UI tests passed 12/12 (2 skipped). |
| U2 | Close to pixel-perfect, animations included | Partial | Known gaps: the font face; no fade under the top bar; the tab bar doesn't collapse on scroll; the floating card shows terminal text instead of formatted text; the photo picker is a placeholder; no "Stopped … ago" times. |
| U3 | Design docs written before re-implementing | In progress | Six mapping agents are running. `docs/design/` holds only the brief so far. The first UI pass was built before this rule was given. |

## Functional plan (`docs/functional-plan.md`)
| # | Item | Status |
|---|---|---|
| 1 | Sample tasks shown only on request | In progress (fn-app) |
| 2 | "+ New channel" | Done: Luiz decided the form; see C13 |
| 3 | Archive session | In progress (fn-app) |
| 4 | Open in ‹agent› | In progress (fn-app) |
| 5 | "+ New session" | **Decision**: needs an agent and folder picker |
| 6 | Pause, resume and delete for scheduled tasks | Likely **Decision**: no menu on screen today; waiting for the agent's finding |
| 7 | Tasks search and sort | In progress (fn-app) |
| 8 | "Stopped 12 min ago" | In progress (fn-server) |
| 9 | Mark resolved | In progress (fn-server) |
| 10 | Channel instructions, icon and colour saved on the server | In progress (fn-server) |
| 11 | Real voice levels | In progress (fn-app) |
| 12 | Summaries on permission cards | Missing |
| 13 | Background tasks | In progress (fn-app) |
| 14 | Task page progress and decisions | Missing |
| 15 | Photos, Camera, Add files | Missing |
| 16 | Suggested and ranked tasks | Missing |
| 17 | Connectors, plugins and skills | Missing, **Decision**: not designed |
| 18 | Make tab | Removed, **Decision** (TN-501): no Make tab; redesign if ever needed |

## Native session view (`docs/native-sessions.md`)
| # | Item | Status |
|---|---|---|
| N1 | Plan for Claude Code, opencode and Pi | In progress: the doc isn't written yet |
| N2 | Real test runs: free models for opencode and Pi, Haiku for Claude Code | In progress. Whether Pi is installed is not known yet. |
| N3 | Styled like the video's session page (decided) | In progress, recorded in the plan brief |
| N4 | Background processes and subagents | In progress |
| N5 | Terminal fallback for harnesses without a structured stream | Done (7e662a6): non-structured agents, images without sb-relay (with `mode_note`), the setting off, and sessions started before stay terminal |
| N7 | Structured opencode sessions: items, stream, prompts, approvals, interrupt, helpers, background jobs | Done (7e662a6, 13ec0d2, 850abca): `docs/native-sessions.md` §11; live test passes on a free model. Claude Code and Pi still terminal |
| N8 | Floating card shows the rendered session and live status, not the terminal (Luiz's bug) | Done (850abca) for structured sessions: session-native.md §10 |
| N6 | "stupid agents" meant subagents | Done: Luiz confirmed it was a speech-recognition slip |

## Second video (04:30 recording, 78 s): native session view
Source: `inbox/ScreenRecording_12-12-2026 04-30-56_1.MP4`. It is being mapped into
`docs/design/session-native.md` (the components) and `docs/design/video2-motion.md`
(the transitions). Detailed items will be added here once those docs are written.

| # | Item | Status |
|---|---|---|
| W1 | Map the second video, docs first | In progress |
| W2 | Native transcript: messages, "Used / Ran …" tool rows, failed state, grouping | Done for opencode (850abca): plus edit diffs and approval rows |
| W3 | Helpers and subagents: running panel with timers, helper Details (Now, Steps, summary, Prompt) | Missing |
| W4 | Bash detail sheet (Command and Output), message and session Details sheets | Missing |
| W5 | The second video's transitions (zoom into a session, card morph, sheets) | Missing |
| W6 | Wire the session screens to the opencode, Claude Code and Pi streams, with the terminal fallback | opencode done (850abca, `/stream` with a poll fallback); Claude Code and Pi missing |

## Other decisions
| # | Item | Status |
|---|---|---|
| D1 | Remaining items not shown in the video are built the way Claude judges best, with their design written first and a manual checklist (`docs/manual-checklist.md`) | Missing (queued after the docs are reconciled) |
| D2 | Haiku step that cleans up speech-to-text before it goes to the agent (fixes misheard words only, uses the last 2–3 messages and project terms, keeps the raw text, falls back on slowness or error) | Done (3d7370e): `docs/voice-cleanup.md`, cleanup_test.go; a live check fixed 3/3 sample sentences in 0.45–0.52 s; on in settings; on the server and the iPhone. The explanation in main's prompt arrives with the next rebuild of main's image. |

## Security: block access to Luiz's real files
| # | Item | Status |
|---|---|---|
| X1 | Close the hole: a worker gets only one project folder strictly inside ~/projects, never ~/projects itself, never Documents, Desktop or home, no hidden folders except channel clones, symlinks resolved | Done (8196140): tests in `internal/host/sandbox_test.go`; the live server refused ~/projects, ~/Documents, ~ and ~/Desktop |
| X2 | Host agents (running directly on the Mac) off | Done: the server runs without `--allow-host-agents` |
| X3 | The live session s2ddf52 had all of ~/projects mounted read-write (started before the fix) | Done: stopped with Luiz's OK; container sb-s2ddf52 is gone; no files touched |
| X4 | Full isolation plan. Luiz chose one container for the server, with sessions inside it at full access and no containers per session | Plan written: `docs/isolation.md` (c6d28fb), phases 0–5. Not built: waiting for Luiz to go ahead |
| X5 | Escape found by the isolation review: a worker writes `core.fsmonitor` or a filter driver into its channel clone's `.git/config`, and the server's `git status` there (on channel delete) runs it on the Mac | Done (c6d28fb): git reads a clone only through a throw-away git directory with no clone config; every git call turns off fsmonitor, hooks, `ext::` and ssh; a `.git` file pointing elsewhere is refused. `internal/server/gitrepo_test.go` fails on the old code (fsmonitor and the filter both ran) and passes now. Live server restarted with it |

## Remote machines over SSH (`docs/machines.md`)

| # | Requirement | Status | Evidence |
|---|---|---|---|
| M1 | Design first, settled in conversation before any code; no test containers yet | Done (design written) | `docs/machines.md`: Luiz's decisions (compute, SSH, user-configured, CLI and API with SSH-config suggestions, warn don't block in CLI and app, no credentials exchanged, docs links for missing harnesses, stale-then-resync), the sb-node thin layer (owns sessions, journal, copied automatically per OS/arch, versions, location), machine selector with main-session pre-select, default plus custom keys, no containers on machines, the remove flow, Windows scheduled task, 14 risk warnings, fixes that need the user shown as copyable commands (never run), the test setup on paper, no open questions |
| M2 | Build it | Phase 1 done (d39f805) | sb-node, server side, CLI `switchboard machines`, test machines; `make machines-test` (TestMachines, all §10 scenarios) passed on main in 85 s; deviations in docs/machines.md §13. Phase 2 left: iPhone machine screens, Windows, native events in the journal, remote attach |

## Production: state durability and schema (`docs/production.md` step 1)

| # | Requirement | Status | Evidence |
|---|---|---|---|
| P1 | State files written atomically: temp file fsynced, renamed, directory fsynced, mode 0600 | Done | `internal/fsutil/atomic.go` `WriteFileAtomic`/`WriteStateFile`, used for registry.json, auth.json, machines.json, known_hosts; `TestWriteFileAtomicFailureLeavesOldFile` |
| P2 | Last good copy kept as `<name>.prev`, only when the current file parses | Done | `WriteStateFile`; `TestWriteStateFileKeepsLastGoodCopy` |
| P3 | Corrupt or missing file recovered from `.prev`, bad file moved to `.corrupt-<ts>`, log line, `state.recovered` event, `server.Recovered()` for the health route | Done | `fsutil.ReadStateFile`, `internal/server/state.go`; `TestReadStateFileRecoversFromPrev`, `TestServerRecoversCorruptRegistry` |
| P4 | Both unusable: refuse to start naming both files, touch nothing, never start empty | Done | `TestReadStateFileBothBadTouchesNothing`, `TestServerRefusesWhenRegistryAndPrevBad`, `TestOpenRecoversAndRefusesBothBad` (auth) |
| P5 | `schema` in registry.json with numbered migrations (ActiveAt folded in), snapshot `.schema-<old>` | Done | `registryMigrations`, `server.RegistrySchema`; `TestRegistryMigratesOnceWithSnapshot`, `TestRegistryMigrationsRunInOrder` |
| P6 | Newer schema refused unless `serve --force-schema` | Done | registry, auth and machines; `TestRegistryNewerSchemaRefusedUnlessForced`, `TestOpenSchema` (auth), `TestStoreSchema` (machines) |
| P7 | auth.json and machines.json have a schema | Done | `auth.Schema`, `machines.Schema` (machines.json becomes an object: rollback to a pre-schema binary needs `machines.json.schema-0`) |
| P8 | A save never drops fields this binary does not know | Done | `fsutil.Extras`; `TestExtrasRoundTrip`, `TestRegistryUnknownFieldsSurviveSaves` |
| P9 | State directory tightened to 0700 at start | Done | `secureStateDir` in `server.New`; `TestSecureDir`, `TestServerTightensStateDir` |

## Production: version, health and a graceful stop (`docs/production.md` step 1a)

| # | Item | Status | Evidence / gap |
|---|---|---|---|
| P10 | One version package: `Version` (X.Y.Z at a clean tag, else `dev-<describe>`), `Build` (`git rev-list --count HEAD`), `Commit`; stamped by the Makefile into the server, sb-node, sb-relay and the containers/main CLI; `node.Version` follows it | Done | `internal/version`, `Makefile` (`LDFLAGS`, `make version`); `TestDefaults`, `TestStampedVersionsAreSafe`, `TestVersionStamped` (builds with ldflags: `version --json`, `sb-node version`) |
| P11 | Compatibility numbers in one place: `api`, `node_proto`/`min_node_proto`, `relay_proto`, `registry_schema` | Done | `internal/version` constants (`node.Proto`/`MinProto` and the relay label check use them), `server.RegistrySchema`; `TestVersionRoute` |
| P12 | `GET /version` for any paired role (owner, main, agent), with version, build, commit, Go, start time, uptime, the protocol numbers, and empty `channel` and `update` | Done | `internal/server/lifecycle.go`; `TestVersionRoute` (3 roles, 401 without a token); contract.md "Version and health" |
| P13 | `GET /health`: no token on loopback, a token of any role elsewhere; checks listeners, registry (and its lock), state files, last tick age, tmux, docker (sandbox on), goroutines, fds, disk; 503 when not ok; slow checks probed in the background | Done | `lifecycle.go`, `health_unix.go`, `Tmux.Ping`, `Sandbox.Ping`; `TestHealthOKAndStaleTick`, `TestHealthProbes` |
| P14 | `switchboard version [--json]` and `switchboard health [--json]` (exit 0/1) | Done | `cmd/switchboard/lifecycle.go`; `TestVersionStamped`, `TestServeStopsGracefully` |
| P15 | Graceful stop on SIGTERM/SIGINT: `server.restarting` to SSE clients and their streams closed, listeners stopped, in-flight requests and the watcher pass (a paste and its Enter) finished, final registry save, exit 0, within 15 s; sessions never touched | Done | `Server.Shutdown`, `Run` waits for its pump and launches; `TestGracefulShutdown` (paste held mid-shutdown), `TestBeginShutdownTwiceAndLateClient`, `TestServeStopsGracefully` (real tmux: the terminal outlives SIGTERM and is reattached) |
| P16 | The app treats `server.restarting` as "reconnecting soon" | Done (no app change) | `CallLine.events()` reconnects 1 s after a stream ends (doubling to 10 s) and resyncs; the session stream reconnects after 2 s; contract.md "Events" |

## Production: service, install, logs (`docs/production.md` step 2)
| # | Item | Status | Evidence / gap |
|---|---|---|---|
| SV1 | LaunchAgent from a template: KeepAlive, RunAtLoad, ThrottleInterval (crash backoff), AbandonProcessGroup (tmux and docker survive), serve's flags, Homebrew PATH, stdout/stderr to a crash log | Done | `internal/service/templates/launchd.plist.tmpl`; `TestRenderLaunchdGolden` (golden file, `plutil -lint`) |
| SV2 | systemd user unit: Restart=always, KillMode=process, WantedBy=default.target; the `loginctl enable-linger` command shown, never run | Done | `templates/systemd.service.tmpl`; `TestRenderSystemdGolden`, `TestInstallLinux` |
| SV3 | `switchboard install [--lan] [--addr] [--binary] [--no-copy] [--log] [--dry-run] [--takeover]`: copies the binary and sb-node to `~/.local/share/switchboard/versions/<v>`, points `current` at it, writes and loads the service | Done | `service.PlanInstall`, `cmd/switchboard/service.go`; `TestInstallDarwin` (fake launchctl), `TestInstallDryRunGolden`, `TestInstallNoCopy` |
| SV4 | A server started by hand: port busy refused with `kill -TERM <pid>`, or stopped with SIGTERM under `--takeover` (switchboard only), wait for the port, then load | Done | `TestInstallBusyPort`, `TestInstallTakeoverRefusesOthers`, `TestInstallWaitTimesOut` |
| SV5 | `switchboard uninstall` (or `install --uninstall`): unload and remove, state, logs, versions and sessions kept | Done | `service.PlanUninstall`; `TestUninstall`, `TestUninstallNothingInstalled` |
| SV6 | serve waits for Docker (Colima) with a backoff instead of failing; /health reports it; Colima at login documented and checked | Done | `prepareSandbox` (5 s doubling to 1 min); `TestPrepareSandboxWaitsForDocker`; doctor `colima-login` |
| SV7 | `switchboard doctor`: tmux, git, docker, colima, images, API key (exists/size/mode only), TLS key, state dir mode, service, health, version, disk, listen addresses; fixes as commands to copy; exit 1 on a missing must-have | Done | `internal/doctor`; 10 tests on fakes (missing tmux, busy port, stranger on the port, Docker down, …) |
| SV8 | Server log outside the state dir (`~/Library/Logs/Switchboard/server.log`; Linux `$XDG_STATE_HOME/switchboard/log/`), `--log FILE`, `-` for stderr, rotated 10 MB × 5 | Done | `internal/logx`; `TestRotatingRotatesAndKeeps`, `TestServeDefaultLogAndLogsCommand` |
| SV9 | log/slog text handler; every existing log line routed into it | Partial | serve's own lines and the machines manager are slog records; `log.Printf` lines go through slog's default; the `fmt.Fprintf(os.Stderr)` lines in internal/server (registry, state, structured) are bridged line by line and not yet converted to fields. `TestServeLogFile` |
| SV10 | `switchboard logs [-f] [-n N]` | Done | `logx.Tail`, `logx.Follow` (through rotations); `TestTail`, `TestFollowAcrossRotation` |
| SV11 | The service installed on this Mac | Missing | Luiz rolls it out: production.md "Rollout on this Mac" |

## Production: backup and restore (`docs/production.md` step 2)

| # | Item | Status | Evidence / gap |
|---|---|---|---|
| B1 | `switchboard backup [--out FILE] [--include-clones] [--include-secrets]`: a tar.gz with `manifest.json` (format, version, build, commit, created, schemas, every file's sha256); default contents registry, auth, machines, `tls-key.pem`, `machines/known_hosts`, the agents; never logs, events, terminals, diag or journals | Done | `internal/backup/backup.go` (`Create`), `cmd/switchboard/backup.go`; `TestDefaultContents`, `TestIncludeSecrets`, `TestRoundTrip` |
| B2 | A consistent set without blocking the server: each file is read whole (renames), the JSON files are read twice and re-read while they change; no lock, no request; a corrupt file is taken from its `.prev`, read only | Done | `readStateSet`; manifest `consistent`; `TestCorruptStateFileUsesPrev` |
| B3 | Secrets (`client.json`, the API key) only with `--include-secrets`; otherwise each is named with why, never read or printed. Clones only with `--include-clones`, with their count and size (about 380 MiB in 2 clones here) | Done | `TestDefaultContents` (no secret value in the output) |
| B4 | Archive 0600 in a 0700 folder, default `~/.local/share/switchboard/backups/`, the newest 10 kept; `--out` never overwrites | Done | `Prune`; `TestRetention`, `TestModes` |
| B5 | `switchboard restore FILE [--dry-run] [--force]`: refuses while the local server answers (or anything listens on its port); checks every sum against the manifest; refuses a newer schema unless `--force`; moves the current files (and a replaced state file's `.prev`) to `<state>/restore-backup-<ts>/`, then writes with `WriteStateFile` / `WriteFileAtomic`; existing clones never touched; `--dry-run` lists create/replace/remove/skip | Done | `internal/backup/restore.go`; `TestRoundTrip`, `TestCorruptRefused` (7 cases), `TestNewerSchemaRefusedUnlessForced`, `TestRefusesWhileServerRuns`, `TestServerAnswersPlainListener`, `TestDryRunChangesNothing`, `TestModes` |
| B6 | Pre-update snapshot for the updater: `backup.Snapshot(stateDir, version)` to `<state>/backups/pre-<version>/` and `backup.RestoreSnapshot` | Done (API and tests; the updater, step 7, will call it) | `internal/backup/snapshot.go`; `TestSnapshotAndRestore` |
| B7 | The first real backup on the Mac | Missing | Run the commands in production.md "The first backup on this Mac" |

## Production: retention (`docs/production.md` step 3)

| # | Item | Status | Evidence / gap |
|---|---|---|---|
| R1 | The policy written first: what is capped, kept, removed and never removed, and how the chat keeps its history | Done | production.md "Step 3: retention", "The policy" |
| R2 | `terminal.log` capped per session (5 MB, rotated to `.1`, one kept) by `switchboard pipe-log` (hidden) under tmux `pipe-pane`; it never stops reading; sessions live before the update are moved from `cat >>` to it at the next server start, losing no output; machine sessions' logs rotated by the server with `node_log_bytes` kept right | Done | `cmd/switchboard/retention.go`, `Tmux.StartPiped`/`Repipe`, `Server.repipeLocked`, `rotateMachineLogLocked`; `TestPipeLogRotatesAndKeepsTheTail`, `TestPipeLogUnderTmux` (real tmux, rotation and a re-pipe mid-output), `TestTerminalLogGoesThroughPipeLog`, `TestMachineLogRotates` |
| R3 | Every reader of `terminal.log` still works after a rotation | Done (none in the server) | Screens, scrollback and the app's terminal view come from `capture-pane`; structured transcripts from `items.jsonl`; `switchboard show` prints the path. `.1` then the current file is the unbroken tail: `TestPipeLogRotatesAndKeepsTheTail` |
| R4 | `events.jsonl` rotated by size (20 MB, three kept) | Done | `writeEventLocked`, `fsutil.CappedFile`; `TestEventsRotateAndReplayBySeq`, `TestCappedFileRotates` |
| R5 | Replay by seq across the rotated files: `GET /events?after=<seq>`, then live, none twice, `: gap` when rotated away | Done (new; the app and the main session resync from the lists and need no change) | `replayEvents`, `serveEvents`; `TestEventsRotateAndReplayBySeq`, `TestEventsRouteReplaysThenGoesLive` |
| R6 | Ended sessions removed after `retention_days` (14): folder (logs, items, raw, outbox, secrets), registry entry, dead tmux pane; never live, pending start/stop/prompt, open tasks, a pending request on it or its task, the current main session, an active channel's newest session, or anything newer | Done | `planPrune`, `Server.Prune`; `TestPruneRules`, `TestPruneTimeBoundary`, `TestPruneLiveMainIsCurrent`, `TestPruneKillsDeadTerminal` |
| R7 | Their tasks archived, not deleted, to `tasks-archive.jsonl` (64 MB, one rotated file), paged by `GET /tasks/archive` | Done (server); the app does not page into it yet | `archiveTasksLocked`, `ArchivedTasks`; `TestArchiveIsReadByTheHistoryRoute` |
| R8 | Pruning from the watcher loop at most hourly (first 10 min after start), logged | Done | `maybePrune`; `TestPruneRunsHourlyFromTick` |
| R9 | Registry saves stay cheap: measured with 10k tasks | Done | `TestRegistrySaveWith10kTasks`: 7.8 MiB, 26 ms a save (0.32 s under `-race`) |
| R10 | Settings `retention_days`, `terminal_log_mb`, `events_mb`, `tasks_archive_mb` in `GET`/`PUT /settings` and `switchboard settings` | Done | `Settings.fillRetention`/`setRetention`; `TestRetentionSettings` |
| R11 | `switchboard prune --dry-run [--state] [--days]`: reads the state folder, never writes it | Done | `server.DryRunPrune`; `TestDryRunChangesNothing` |
| R12 | Rolled out on this Mac | Missing | production.md "Step 3: retention", "Rollout" (run the dry run first) |

## Security: encrypted connections (TN-494, `docs/security.md`)

| # | Item | Status | Evidence / gap |
|---|---|---|---|
| SEC1 | All client traffic over TLS, no plain-text mode; the internal clients too | Done | `ListenerSet` serves `ServeTLS` only; `TestWireCarriesNoPlainText` (tapped bytes: no request, token, body or answer), `TestPlainHTTPIsRefused` |
| SEC2 | The server makes its own key and certificate; the phone trusts it by pin from pairing | Done | `internal/tlsx`; the pairing link carries `pin` (`cmd/switchboard/pair.go`); `ServerTrustTests.testPinMatchesGo` |
| SEC3 | Unpaired devices, wrong tokens and wrong keys are refused | Done | `TestEveryRouteRefusesUnpairedCallers` (every route, 5 kinds of bad caller), `TestWrongKeyIsRefusedBeforeAnyRequest`, `TestKeyMismatchSaysPairAgain` |
| SEC4 | Rotate the certificate and re-pair | Done (live after a server reinstall and an app install) | `switchboard cert rotate`, `POST /tls/rotate`; `TestRotateCertificate`, `TestRotateServesANewKey`, `TestCertRotate`; the iPhone's `KeyChangedView` |
| SEC5 | No secret in logs or diagnostics | Done | `internal/redact`; `TestHandlerRedactsSecrets`, `TestStoreRedactsSecrets` |
| SEC6 | Private addresses by default; `--any-address` only with TLS and pairing, with a warning | Done | `server.CheckAnyAddress`, `ListenerSet.AnyAddress`, `Guard.AnyAddress`; `anyaddr_test.go`; doctor warns |
| SEC7 | A packet capture shows no readable traffic | Manual | `docs/security.md`, "By hand: a packet capture" (needs sudo) |
