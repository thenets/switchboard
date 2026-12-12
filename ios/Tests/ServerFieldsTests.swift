import XCTest
@testable import Switchboard

/// What the app reads from the server's newer fields: a session's last
/// activity, a task's resolved flag, a channel's instructions and look.
final class ServerFieldsTests: XCTestCase {
    private let now = ServerTime.parse("2026-12-12T12:00:00Z")!

    func testAgo() {
        func ago(_ seconds: TimeInterval) -> String { Ago.text(now.addingTimeInterval(-seconds), now: now) }
        XCTAssertEqual(ago(0), "just now")
        XCTAssertEqual(ago(59), "just now")
        XCTAssertEqual(ago(-30), "just now") // a clock a little ahead
        XCTAssertEqual(ago(60), "1 min ago")
        XCTAssertEqual(ago(12 * 60 + 40), "12 min ago")
        XCTAssertEqual(ago(3600), "1 hr ago")
        XCTAssertEqual(ago(18 * 3600 + 59 * 60), "18 hr ago")
        XCTAssertEqual(ago(86400), "1 day ago")
        XCTAssertEqual(ago(2 * 86400 + 5), "2 days ago")
        XCTAssertEqual(ago(15 * 86400), "2 wk ago")
    }

    private func session(_ status: String, activeAt: String? = nil) -> AgentSession {
        AgentSession(id: "s1", name: nil, agent: "opencode", dir: "/Users/luiz/projects/mymac", status: status,
                     prompt: nil, prompt_text: nil, active_at: activeAt)
    }

    func testSessionsSheetDetail() {
        XCTAssertEqual(session("waiting").sheetDetail(now: now), "Needs input · mymac")
        XCTAssertEqual(session("busy").sheetDetail(now: now), "Working · mymac")
        XCTAssertEqual(session("starting").sheetDetail(now: now), "Working · mymac")
        XCTAssertEqual(session("idle", activeAt: "2026-12-12T11:47:59.5Z").sheetDetail(now: now),
                       "Stopped 12 min ago · mymac")
        XCTAssertEqual(session("exited", activeAt: "2026-12-12T08:00:00Z").sheetDetail(now: now),
                       "Stopped 4 hr ago · mymac")
        // An older server sends no active_at.
        XCTAssertEqual(session("idle").sheetDetail(now: now), "Idle · mymac")
        XCTAssertEqual(session("lost").sheetDetail(now: now), "Stopped · mymac")
    }

    func testDecodesActiveAt() throws {
        let json = #"{"id":"s1","agent":"fake","dir":"/x/y","status":"idle","active_at":"2026-12-12T11:00:00Z"}"#
        let s = try JSONDecoder().decode(AgentSession.self, from: Data(json.utf8))
        XCTAssertEqual(s.sheetDetail(now: now), "Stopped 1 hr ago · y")
    }

    func testResolvedTasksGoToResolved() {
        func task(_ id: String, _ status: String, resolved: Bool? = nil) -> TabTask {
            TabTask(id: id, session: "s1", text: "do it", status: status, channel: "c1", resolved: resolved)
        }
        let board = TaskBoard.build(tasks: [task("w", "waiting", resolved: true), task("r", "running", resolved: true),
                                            task("open", "waiting"), task("d", "done", resolved: false)],
                                    schedules: [], channelNames: ["c1": "infra"], now: now)
        XCTAssertEqual(board[.important]?.map(\.id), ["open"])
        XCTAssertEqual(board[.resolved]?.map(\.id), ["w", "r", "d"])
        XCTAssertTrue(board[.canWait]!.allSatisfy(\.isSample))

        let json = #"{"id":"t1","session":"s1","text":"x","status":"running","resolved":true}"#
        let t = try? JSONDecoder().decode(TabTask.self, from: Data(json.utf8))
        XCTAssertEqual(t?.resolved, true)
    }

    private func channel(_ id: String, instructions: String? = nil, icon: String? = nil, color: String? = nil) -> Channel {
        Channel(id: id, name: "infra", topic: "the topic", repo: "/srv/infra", dir: "/srv/infra", branch: nil,
                agent: "opencode", pending: nil, archived: nil, status: "idle", summary: nil, queued: 0,
                running: nil, session: nil, instructions: instructions, icon: icon, color: color)
    }

    private func clear(_ id: String) {
        for k in ["look", "instructions", "migrated"] {
            UserDefaults.standard.removeObject(forKey: "sb.channel.\(k).\(id)")
        }
    }

    func testChannelLookAndInstructionsComeFromTheServer() {
        let id = "test-\(UUID().uuidString)"
        defer { clear(id) }
        SidebarStore.setLook(SidebarLook(icon: "house", color: "4AB645", name: "Infra"), for: id)
        SidebarStore.setInstructions("old local", for: id)
        let served = channel(id, instructions: "Be brief.", icon: "bolt", color: "9589E7")
        let look = SidebarStore.look(served)
        XCTAssertEqual(look.icon, "bolt")
        XCTAssertEqual(look.color, "9589E7")
        XCTAssertEqual(look.name, "Infra") // the shown name stays on the phone
        XCTAssertEqual(SidebarStore.instructions(served), "Be brief.")
        XCTAssertEqual(SidebarStore.subtitle(served), "Be brief.")
        XCTAssertNil(SidebarStore.migration(served)) // the server has them: nothing to send
    }

    func testMigrationUploadsOnlyWhatTheServerLacksAndOnlyOnce() {
        let id = "test-\(UUID().uuidString)"
        defer { clear(id) }
        XCTAssertNil(SidebarStore.migration(channel(id)), "nothing kept here")

        SidebarStore.setLook(SidebarLook(icon: "house", color: "4AB645"), for: id)
        SidebarStore.setInstructions("Answer in Portuguese.", for: id)
        let m = SidebarStore.migration(channel(id))
        XCTAssertEqual(m?.instructions, "Answer in Portuguese.")
        XCTAssertEqual(m?.icon, "house")
        XCTAssertEqual(m?.color, "4AB645")
        // Before it's uploaded the phone's values still show.
        XCTAssertEqual(SidebarStore.look(channel(id)).icon, "house")
        XCTAssertEqual(SidebarStore.instructions(channel(id)), "Answer in Portuguese.")

        // The server has a look already: only the instructions go.
        let partial = SidebarStore.migration(channel(id, color: "E56E9A"))
        XCTAssertEqual(partial?.instructions, "Answer in Portuguese.")
        XCTAssertNil(partial?.icon)

        SidebarStore.markMigrated(id)
        XCTAssertNil(SidebarStore.migration(channel(id)))
    }
}
