import Foundation

/// SB_SAMPLE_NATIVE=1: a native transcript shaped like the second
/// recording (session-native.md §1), in the normalized item format of
/// docs/native-sessions.md §3.3, so the native page can be built and
/// checked before the backend sends it. The unit tests decode it too.
/// `{{ago:N}}` is replaced by the time N seconds before now.
enum NativeSample {
    static let enabled = ProcessInfo.processInfo.environment["SB_SAMPLE_NATIVE"] == "1"

    static func transcript(now: Date = Date()) -> NativeTranscript {
        let data = Data(json(now: now).utf8)
        guard let snap = try? JSONDecoder().decode(NativeSnapshot.self, from: data) else { return NativeTranscript() }
        return NativeTranscript(snapshot: snap)
    }

    static func json(now: Date = Date()) -> String {
        let f = ISO8601DateFormatter()
        var out = template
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
}
