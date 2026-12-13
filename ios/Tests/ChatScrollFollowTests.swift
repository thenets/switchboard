import XCTest
@testable import Switchboard

final class ChatScrollFollowTests: XCTestCase {
    private func geometry(_ gap: CGFloat, content: CGFloat = 1800, height: CGFloat = 600,
                          bottomInset: CGFloat = 0) -> ChatScrollFollow.Geometry {
        .init(gap: gap, contentHeight: content, containerHeight: height,
              topInset: 130, bottomInset: bottomInset)
    }

    func testDragNeverSnapsBackWhileCrossingThreshold() {
        var chat = ChatScrollFollow()
        XCTAssertFalse(chat.update(from: geometry(0), to: geometry(6)))
        XCTAssertFalse(chat.update(from: geometry(6), to: geometry(40)))
        XCTAssertTrue(chat.following)
        XCTAssertFalse(chat.update(from: geometry(40), to: geometry(41)))
        XCTAssertFalse(chat.following)
        XCTAssertFalse(chat.update(from: geometry(41), to: geometry(120)))
        XCTAssertFalse(chat.following)
    }

    func testOneMoreLineInSameReply() {
        var chat = ChatScrollFollow()
        let grown = geometry(23, content: 1823)
        XCTAssertTrue(chat.update(from: geometry(0), to: grown))
        XCTAssertFalse(chat.update(from: grown, to: geometry(0, content: 1823)))
        XCTAssertTrue(chat.following)
    }

    func testLayoutCannotUnpinBetweenUpdates() {
        var chat = ChatScrollFollow()
        let reply = geometry(180, content: 1980)
        let composer = geometry(270, content: 1980, height: 510)
        let keyboard = geometry(530, content: 1980, height: 510, bottomInset: 260)
        XCTAssertTrue(chat.update(from: geometry(0), to: reply))
        XCTAssertTrue(chat.update(from: reply, to: composer))
        XCTAssertTrue(chat.update(from: composer, to: keyboard))
        XCTAssertTrue(chat.following)
    }

    func testJumpResumesSmallLayoutCorrections() {
        var chat = ChatScrollFollow()
        XCTAssertFalse(chat.update(from: geometry(0), to: geometry(100)))
        XCTAssertFalse(chat.following)
        chat.jumpToLatest()
        XCTAssertFalse(chat.update(from: geometry(100), to: geometry(70)))
        XCTAssertTrue(chat.following)
        XCTAssertFalse(chat.update(from: geometry(70), to: geometry(0)))
        XCTAssertTrue(chat.update(from: geometry(0), to: geometry(12, content: 1812)))
    }

    func testReaderStaysPutUntilReturningToBottom() {
        var chat = ChatScrollFollow()
        XCTAssertFalse(chat.update(from: geometry(0), to: geometry(120)))
        let arrival = geometry(280, content: 1960)
        XCTAssertFalse(chat.update(from: geometry(120), to: arrival))
        XCTAssertFalse(chat.following)
        let near = geometry(18, content: 1960)
        XCTAssertFalse(chat.update(from: arrival, to: near))
        XCTAssertTrue(chat.following)
        XCTAssertTrue(chat.update(from: near, to: geometry(100, content: 2042)))
    }
}
