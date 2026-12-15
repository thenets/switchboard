import XCTest
@testable import Switchboard

final class GroupingTests: XCTestCase {
    func testChannelWinsAcrossHarnessesAndDirectories() {
        let groups = SessionGroup.groups(for: [
            LiveSession(id: "a", harness: .claude, directory: "/a", pid: nil, channel: "team"),
            LiveSession(id: "b", harness: .codex, directory: "/b", pid: nil, channel: "team"),
            LiveSession(id: "c", harness: .opencode, directory: "/team", pid: nil),
            LiveSession(id: "d", harness: .codex, directory: nil, pid: nil)
        ])
        XCTAssertEqual(groups.count, 3)
        XCTAssertEqual(groups.first { $0.id == .channel("team") }?.sessions.map(\.id), ["a","b"])
        XCTAssertEqual(groups.last?.id, .ungrouped)
    }

    func testWorktreeAndDuplicateProjectNames() throws {
        let fm = FileManager.default
        let tmp = fm.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? fm.removeItem(at: tmp) }
        let repo = tmp.appendingPathComponent("a/client")
        let subdir = repo.appendingPathComponent("Sources")
        let other = tmp.appendingPathComponent("b/client")
        try fm.createDirectory(at: subdir, withIntermediateDirectories: true)
        try fm.createDirectory(at: other, withIntermediateDirectories: true)
        try Data().write(to: repo.appendingPathComponent(".git"))
        let groups = SessionGroup.groups(for: [
            LiveSession(id: "1", harness: .codex, directory: repo.path, pid: nil),
            LiveSession(id: "2", harness: .opencode, directory: subdir.path, pid: nil),
            LiveSession(id: "3", harness: .codex, directory: other.path, pid: nil)
        ])
        XCTAssertEqual(groups.count, 2)
        XCTAssertEqual(Set(groups.map(\.name)).count, 2)
        XCTAssertEqual(groups.map { $0.sessions.count }.sorted(), [1, 2])
    }
}
