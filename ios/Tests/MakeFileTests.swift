import XCTest
@testable import Switchboard

/// The Make tab's rows from the server's GET /files/recent (tasks.md §9.4).
final class MakeFileTests: XCTestCase {
    private let now = ServerTime.parse("2026-12-12T12:00:00Z")!

    func testDecodesTheServersFile() throws {
        let list = try JSONDecoder().decode([RecentFile].self, from: Data("""
        [{"path":"/p/proj/docs/plan.md","rel":"docs/plan.md","name":"plan.md","folder":"/p/proj",
          "change":"modified","modified":"2026-12-12T11:40:00Z","session":"s7","session_name":"builder",
          "agent":"opencode","channel":"c1"},
         {"path":"/p/x/gone.patch","rel":"gone.patch","name":"gone.patch","folder":"/p/x",
          "change":"deleted","modified":"2026-12-10T12:00:00Z"}]
        """.utf8))
        let rows = list.map(MakeFile.init)
        XCTAssertEqual(rows[0].type, "MD")
        XCTAssertEqual(rows[0].kind, .markdown)
        XCTAssertEqual(rows[0].session, "s7")
        XCTAssertEqual(rows[0].subtitle(now: now), "MD · 20 min ago · builder")
        XCTAssertEqual(rows[1].subtitle(now: now), "Deleted · 2 days ago · x", "no session: the folder's name")
        XCTAssertTrue(rows[1].deleted)
    }

    func testKindsByExtension() {
        XCTAssertEqual(MakeFile.kind(forName: "notes.markdown").1, "MD")
        XCTAssertEqual(MakeFile.kind(forName: "fix.diff").0, .patch)
        XCTAssertEqual(MakeFile.kind(forName: "index.html").0, .webPage)
        XCTAssertEqual(MakeFile.kind(forName: "shot.PNG").0, .image)
        XCTAssertEqual(MakeFile.kind(forName: "report.pdf").0, .document(preview: false))
        XCTAssertEqual(MakeFile.kind(forName: "main.go").0, .code)
        XCTAssertEqual(MakeFile.kind(forName: "main.go").1, "GO")
        XCTAssertEqual(MakeFile.kind(forName: "Makefile").1, "File")
    }

    func testAges() {
        XCTAssertEqual(MakeFile.age(now.addingTimeInterval(-20), now: now), "now")
        XCTAssertEqual(MakeFile.age(now.addingTimeInterval(-20 * 3600), now: now), "20 hr ago")
        XCTAssertEqual(MakeFile.age(now.addingTimeInterval(-3 * 86400), now: now), "3 days ago")
        XCTAssertEqual(MakeFile.age(now.addingTimeInterval(-9 * 86400), now: now), "last wk")
        XCTAssertEqual(MakeFile.age(now.addingTimeInterval(-15 * 86400), now: now), "2 wk ago")
    }

    func testSamplesAreOurs() {
        XCTAssertEqual(MakeFile.samples.count, 8)
        XCTAssertFalse(MakeFile.samples.contains { $0.name.contains("Claude") })
    }
}
