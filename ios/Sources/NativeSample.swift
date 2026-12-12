import Foundation

/// SB_SAMPLE_NATIVE=1: a native transcript shaped like the second
/// recording (session-native.md §1), in the normalized item format of
/// docs/native-sessions.md §3.3, so the native page can be built and
/// checked before the backend sends it. The unit tests decode it too.
/// SB_SAMPLE_NATIVE=recorded: a real opencode session as the server folded
/// it (internal/native/testdata, cut while a helper and a background job
/// run), on the session page and the floating card (with SB_SAMPLE_FLOAT=1).
/// `{{ago:N}}` is replaced by the time N seconds before now.
enum NativeSample {
    private static let env = ProcessInfo.processInfo.environment["SB_SAMPLE_NATIVE"]
    static let enabled = env == "1" || env == "recorded"
    static let recorded = env == "recorded"

    static func transcript(now: Date = Date(), recorded: Bool = NativeSample.recorded) -> NativeTranscript {
        let data = Data(json(now: now, recorded: recorded).utf8)
        guard let snap = try? JSONDecoder().decode(NativeSnapshot.self, from: data) else { return NativeTranscript() }
        return NativeTranscript(snapshot: snap)
    }

    static func json(now: Date = Date(), recorded: Bool = NativeSample.recorded) -> String {
        let f = ISO8601DateFormatter()
        var out = recorded ? recordedTemplate : template
        while let r = out.range(of: #"\{\{ago:(\d+)\}\}"#, options: .regularExpression) {
            let n = Double(out[r].dropFirst(6).dropLast(2)) ?? 0
            out.replaceSubrange(r, with: f.string(from: now.addingTimeInterval(-n)))
        }
        return out
    }

    static let template = #"""
    {
      "seq": 120,
      "state": {"status": "busy", "busy": true, "running": 2, "host": "mymac", "online": true},
      "items": [
        {"id": "u1", "type": "user_message", "origin": "channel", "sender": "Switchboard", "channel": "switchboard",
         "status": "done", "started": "{{ago:900}}",
         "text": "This answers your question about the New channel form. Earlier on the call, Luiz said he sees no problem with a bottom sheet, since it's only a little data and more concise. The attached lines come after that: first he said it's fine for the sheet to expand to the entire screen. Then, after hearing the folder list may be long, he asked for the folder picker to push its own screen inside the sheet.\n\nSo: make the New channel form a bottom sheet in the sheet style of the reference. It grows to full height while typing or when needed, and the folder picker can push its own screen inside the sheet."},
        {"id": "t1", "type": "tool_call", "status": "done", "tool": {"name": "mcp__notes__ReadNotifications", "kind": "other"},
         "output": {"text": "3 unread notifications\n- build 412 passed\n- PR #88 merged\n- channel #docs: 2 new messages"}},
        {"id": "m1", "type": "subagent_message", "subagent": "a1", "status": "done",
         "text": "**Done with the folder picker.** It pushes inside the sheet's own `NavigationStack` and pops back with the folder set. Unit tests pass."},
        {"id": "t2", "type": "tool_call", "status": "done", "exit": 0, "tool": {"name": "bash", "kind": "shell"},
         "command": "git merge --no-ff -q fn-server -m \"Merge fn-server: native sessions plan\" && echo merged",
         "output": {"text": "8dd4439 Merge fn-server: native sessions plan\nmerged"}},
        {"id": "a1", "type": "subagent", "agent": "general-purpose", "title": "Build New channel sheet", "status": "running",
         "started": "{{ago:290}}", "steps": 49,
         "now": ["Running N=/private/tmp/scratch/build && xcodebuild -scheme Switchboard test", "Ran SP=/private/tmp/scratch && ls $SP", "Ran cd /private/tmp/scratch/worktree && git status"],
         "summary": {"commands": 43, "reads": 1, "created": 4, "lines_added": 860},
         "prompt": "You work in the git worktree `/Users/luiz/projects/switchboard/.claude/worktrees/new-channel`.\n\n**What Luiz decided:**\n- A bottom sheet, opened from the sidebar's + New channel row.\n- Three fields: name, project folder, agent.\n- Medium and large detents; large while typing.\n- The folder is picked on a screen pushed inside the sheet.\n\nBuild it from the design tokens in `Theme.swift`, add unit tests for the name rules, and write a UI test that creates a channel against the sample server. Commit on your branch; don't merge."},
        {"id": "a1-1", "type": "tool_call", "parent": "a1", "status": "done", "tool": {"name": "bash", "kind": "shell"}, "command": "cd /private/tmp/scratch/worktree && git status", "output": {"text": "On branch new-channel\nnothing to commit, working tree clean"}},
        {"id": "a1-2", "type": "tool_call", "parent": "a1", "status": "running", "tool": {"name": "bash", "kind": "shell"}, "command": "xcodebuild -scheme Switchboard test"},
        {"id": "m2", "type": "subagent_message", "subagent": "a1", "status": "done",
         "text": "Started on the sheet. The header and the name card are in; next the folder picker."},
        {"id": "x1", "type": "assistant_text", "status": "done", "text": "Resolving the merge conflict in the Tasks tab, then I'll run the tests."},
        {"id": "t3", "type": "tool_call", "status": "done", "exit": 0, "tool": {"name": "bash", "kind": "shell"}, "command": "git diff --name-only --diff-filter=U", "output": {"text": "ios/Sources/TasksTab.swift"}},
        {"id": "t4", "type": "tool_call", "status": "done", "exit": 0, "tool": {"name": "bash", "kind": "shell"}, "command": "git checkout --theirs ios/Sources/TasksTab.swift && git add -A", "output": {"text": ""}},
        {"id": "t5", "type": "tool_call", "status": "failed", "exit": 1, "failed": true, "tool": {"name": "bash", "kind": "shell"},
         "command": "python3 - <<'EOF'\nimport json\nprint(json.load(open('board.json'))['tasks'][0])\nEOF",
         "output": {"text": "Traceback (most recent call last):\n  File \"<stdin>\", line 2, in <module>\nFileNotFoundError: [Errno 2] No such file or directory: 'board.json'"}},
        {"id": "t6", "type": "tool_call", "status": "done", "exit": 0, "tool": {"name": "bash", "kind": "shell"}, "command": "ls ios/Tests", "output": {"text": "TaskBoardTests.swift\nFixtures.swift"}},
        {"id": "t7", "type": "tool_call", "status": "done", "exit": 0, "tool": {"name": "bash", "kind": "shell"}, "command": "grep -n sampleTasks ios/Tests/TaskBoardTests.swift", "output": {"text": "41:        XCTAssertTrue(board.sampleTasks.isEmpty)"}},
        {"id": "x2", "type": "assistant_text", "status": "done",
         "text": "The test still assumed the sample tasks fill the board. **Rebuilding the rest from the video:**\n\n1. **The empty state** comes first: no samples unless `SB_SAMPLE_TASKS=1`.\n2. The filter label shows the channel's icon in its colour.\n\n```sh\nsed -i '' '/XCTAssertTrue(board.sampleTasks/d' ios/Tests/TaskBoardTests.swift\n```"},
        {"id": "t8", "type": "tool_call", "status": "done", "exit": 0, "tool": {"name": "bash", "kind": "shell"},
         "command": "sed -i '' '/XCTAssertTrue(board.sampleTasks.isEmpty)/d' ios/Tests/TaskBoardTests.swift", "output": {"text": ""}},
        {"id": "th1", "type": "thinking", "status": "done", "duration": 6, "text": "The unit tests pass now; the Go tests are next."},
        {"id": "x3", "type": "assistant_text", "status": "done", "text": "Unit tests pass. Next: run the Go tests and reconcile the design docs."},
        {"id": "a2", "type": "subagent", "agent": "general-purpose", "title": "Reconcile design docs", "status": "running",
         "started": "{{ago:21}}", "steps": 3, "now": ["Running grep -rn motion.panelMorph docs/design", "Read docs/design/motion.md"],
         "summary": {"commands": 2, "reads": 1},
         "prompt": "Read `docs/design/*.md` and list every value that two docs give differently. Don't edit them."},
        {"id": "t9", "type": "tool_call", "status": "running", "tool": {"name": "bash", "kind": "shell"}, "command": "go test ./internal/..."},
        {"id": "b1", "type": "background", "kind": "shell", "status": "done", "command": "npm run dev", "title": "npm run dev", "exit": 0,
         "started": "{{ago:1200}}", "ended": "{{ago:600}}", "output_tail": "ready in 412 ms"}
      ]
    }
    """#

    /// A real opencode 2.5.1 run through sb-relay, folded by the server
    /// (`internal/native/testdata/opencode-session.jsonl`, first 104 lines):
    /// a read, a shell command, an approved edit, a background loop still
    /// running, a helper running `wc -c`, a failed `cat`.
    static let recordedTemplate = #"""
    {
     "seq": 73,
     "items": [
      {
       "id": "u-msg_269f2e03d0014EIE5DtPhhiSdf",
       "origin": "terminal",
       "started": "{{ago:61}}",
       "status": "done",
       "text": "Run the shell command `wc -l notes.txt`, then use your edit tool to change beta to BETA in notes.txt. Reply with one short sentence.",
       "type": "user_message"
      },
      {
       "duration": 0.5,
       "ended": "{{ago:59}}",
       "id": "r-msg_269f2e0640017NgFUTietc0411-0",
       "started": "{{ago:59}}",
       "status": "done",
       "text": "Let me look at the working directory.",
       "type": "thinking"
      },
      {
       "command": "wc -l notes.txt",
       "ended": "{{ago:59}}",
       "exit": 0,
       "id": "c-call_32875ed46bb34b6cbad67266",
       "input": {
        "command": "wc -l notes.txt",
        "workdir": "/work"
       },
       "output": {
        "text": "2 notes.txt\n",
        "truncated": false
       },
       "started": "{{ago:59}}",
       "status": "done",
       "title": "wc -l notes.txt",
       "tool": {
        "kind": "shell",
        "name": "shell"
       },
       "type": "tool_call"
      },
      {
       "ended": "{{ago:59}}",
       "id": "c-call_ff26d6c68d9c4c6aadec41f5",
       "input": {
        "path": "/work/notes.txt"
       },
       "output": {
        "text": "Read file /work/notes.txt, lines 1-2\n1: alpha\n2: beta",
        "truncated": false
       },
       "started": "{{ago:59}}",
       "status": "done",
       "title": "notes.txt",
       "tool": {
        "kind": "read",
        "name": "read"
       },
       "type": "tool_call"
      },
      {
       "ended": "{{ago:32}}",
       "files": [
        {
         "additions": 1,
         "deletions": 1,
         "patch": "Index: notes.txt\n===================================================================\n--- notes.txt\n+++ notes.txt\n@@ -1,2 +1,2 @@\n alpha\n-beta\n+BETA\n",
         "path": "notes.txt",
         "status": "modified"
        }
       ],
       "id": "c-call_7be5edace1374f9c9a642a08",
       "input": {
        "newString": "BETA",
        "oldString": "beta",
        "path": "/work/notes.txt"
       },
       "lines_added": 1,
       "lines_removed": 1,
       "output": {
        "text": "Edited notes.txt (1 replacement)",
        "truncated": false
       },
       "started": "{{ago:58}}",
       "status": "done",
       "title": "notes.txt",
       "tool": {
        "kind": "edit",
        "name": "edit"
       },
       "type": "tool_call"
      },
      {
       "answer": "once",
       "call": "c-call_7be5edace1374f9c9a642a08",
       "ended": "{{ago:32}}",
       "files": [
        {
         "additions": 1,
         "deletions": 1,
         "patch": "Index: notes.txt\n===================================================================\n--- notes.txt\n+++ notes.txt\n@@ -1,2 +1,2 @@\n alpha\n-beta\n+BETA\n",
         "path": "notes.txt",
         "status": "modified"
        }
       ],
       "id": "p-per_269f2ecad0010tmSB534HXhETW",
       "request": "per_269f2ecad0010tmSB534HXhETW",
       "started": "{{ago:58}}",
       "status": "done",
       "title": "Edit notes.txt",
       "action": "edit",
       "type": "permission"
      },
      {
       "ended": "{{ago:31}}",
       "id": "x-msg_269f34f550019FiRRGV22XpAsd-0",
       "started": "{{ago:31}}",
       "status": "done",
       "text": "`notes.txt` has 2 lines, and `beta` is now `BETA`.",
       "type": "assistant_text"
      },
      {
       "duration": 29.5,
       "ended": "{{ago:31}}",
       "id": "e-evt_269f35356001fDOSh2j8H0YN9t",
       "outcome": "done",
       "started": "{{ago:61}}",
       "status": "done",
       "type": "turn"
      },
      {
       "id": "u-msg_269f3a6ad001vwUJkZcJUPJdVA",
       "origin": "terminal",
       "started": "{{ago:10}}",
       "status": "done",
       "text": "Three things, in this order. 1) Start the shell command `for i in 1 2 3; do echo tick $i; sleep 2; done` in the background (do not wait for it). 2) Use your subagent tool to have a helper run `wc -c notes.txt` and report the number. 3) Run `cat missing-file.txt` (it will fail, that is fine). Then reply with one short sentence.",
       "type": "user_message"
      },
      {
       "duration": 2.3,
       "ended": "{{ago:7}}",
       "id": "r-msg_269f3a6c3001v1gjMGJXrOBGEN-0",
       "started": "{{ago:9}}",
       "status": "done",
       "text": "Do these in order: start background command, then subagent, then cat missing-file. Steps 1 and 2 are independent-ish but order matters: background first, then spawn subagent. Let me do shell background, then subagent. Actually I should do them sequentially per \"in this order\", but I can make calls in one block. Better sequential.\n\nStep 1: shell with background true.\nStep 2: subagent.\nStep 3: cat.\n\nLet me do step 1 and step 2 in same block? The instruction says in this order. Launching background command then subagent — if in same block they run concurrently, but background returns immediately anyway. Safer to do step 1, then step 2, then step 3. But subagent runs in background and returns immediately too. Then step 3. I could combine step 1 and 2 since both return immediately. But to respect ordering, do sequentially.",
       "type": "thinking"
      },
      {
       "background": true,
       "command": "for i in 1 2 3; do echo tick $i; sleep 2; done",
       "ended": "{{ago:7}}",
       "id": "c-call_7d393b5f7513414588f1b4ae",
       "input": {
        "background": true,
        "command": "for i in 1 2 3; do echo tick $i; sleep 2; done",
        "workdir": "/work"
       },
       "output": {
        "text": "Command moved to the background (shell ID: sh_269f3b37f001387emrcR0nT38K).\nPID: 73\nOutput is streaming to: /home/node/.local/share/opencode/shell/bc7447dce6aa45fd13129230dddc6abeb62cb974/sh_269f3b37f001387emrcR0nT38K.out\nYou will be notified automatically when the command finishes. The notification will include the command's output. Unless the user explicitly asks otherwise, DO NOT poll for completion, even if you need the final result to continue. Repeatedly sleeping and reading or searching the output file is polling, not useful work. You may read the current output if it lets you do useful work now, but do not repeatedly check it while waiting for the command to finish. Keep working on anything that does not depend on the result. If you have nothing else to do, end your response; you will be resumed automatically when the command finishes.",
        "truncated": false
       },
       "started": "{{ago:7}}",
       "status": "done",
       "title": "for i in 1 2 3; do echo tick $i; sleep 2; done",
       "tool": {
        "kind": "shell",
        "name": "shell"
       },
       "type": "tool_call"
      },
      {
       "can_stop": true,
       "command": "for i in 1 2 3; do echo tick $i; sleep 2; done",
       "id": "b-sh_269f3b37f001387emrcR0nT38K",
       "kind": "shell",
       "started": "{{ago:7}}",
       "status": "running",
       "title": "for i in 1 2 3; do echo tick $i; sleep 2; done",
       "type": "background"
      },
      {
       "ended": "{{ago:5}}",
       "id": "c-call_811f43f74e354b71b63412a2",
       "input": {
        "agent": "general",
        "description": "Run wc -c notes.txt",
        "prompt": "Run the shell command `wc -c notes.txt` in the working directory /work and report the exact numeric output (byte count) back to me. Do nothing else."
       },
       "output": {
        "text": "The subagent is working in the background (sessionID: ses_d960c461fffenmMKXYLzeyFI6N). You will receive a <background-result kind=\"subagent\"> message when it goes idle, and again after each later round of work.\nDO NOT sleep, poll, proactively check on its progress, or duplicate this subagent's work.\nWork on non-overlapping tasks, or briefly tell the user what you launched and end your response.\nTo send it follow-ups or change its instructions while it runs, call subagent again with this sessionID.",
        "truncated": false
       },
       "started": "{{ago:6}}",
       "status": "done",
       "subagent": "a-ses_d960c461fffenmMKXYLzeyFI6N",
       "title": "Run wc -c notes.txt",
       "tool": {
        "kind": "subagent",
        "name": "subagent"
       },
       "type": "tool_call"
      },
      {
       "agent": "general",
       "id": "a-ses_d960c461fffenmMKXYLzeyFI6N",
       "now": [
        "Running wc -c notes.txt"
       ],
       "prompt": "Run the shell command `wc -c notes.txt` in the working directory /work and report the exact numeric output (byte count) back to me. Do nothing else.",
       "started": "{{ago:5}}",
       "status": "running",
       "steps": 1,
       "summary": {},
       "title": "Run wc -c notes.txt",
       "type": "subagent"
      },
      {
       "command": "cat missing-file.txt",
       "ended": "{{ago:4}}",
       "exit": 1,
       "failed": true,
       "id": "c-call_0e66b4aaa0e445f38818fe85",
       "input": {
        "command": "cat missing-file.txt",
        "workdir": "/work"
       },
       "output": {
        "text": "cat: missing-file.txt: No such file or directory\n\nExit code: 1",
        "truncated": false
       },
       "started": "{{ago:4}}",
       "status": "failed",
       "title": "cat missing-file.txt",
       "tool": {
        "kind": "shell",
        "name": "shell"
       },
       "type": "tool_call"
      },
      {
       "command": "wc -c notes.txt",
       "id": "c-call_b520eeb71c624fa6b4ebbd77",
       "input": {
        "command": "wc -c notes.txt",
        "workdir": "/work"
       },
       "parent": "a-ses_d960c461fffenmMKXYLzeyFI6N",
       "started": "{{ago:4}}",
       "status": "running",
       "title": "wc -c notes.txt",
       "tool": {
        "kind": "shell",
        "name": "shell"
       },
       "type": "tool_call"
      }
     ],
     "state": {
      "status": "busy",
      "busy": true,
      "running": 2,
      "online": true,
      "activity": "Running wc -c notes.txt",
      "harness": "opencode",
      "harness_session": "ses_d960d69c8ffeoHHO3EewMYrHo7",
      "since": "{{ago:10}}",
      "host": "mymac"
     }
    }
    """#
}
