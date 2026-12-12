import XCTest
@testable import Switchboard

final class ProfileTests: XCTestCase {
    let luiz = OwnerProfile(name: "Luiz", callMe: "Luiz", pronunciation: nil, language: "English")

    func testDecodesTheServersProfile() throws {
        let json = #"{"name":"Luiz","call_me":"Lu","pronunciation":"LOO-eez","language":"English"}"#
        let p = try JSONDecoder().decode(OwnerProfile.self, from: Data(json.utf8))
        XCTAssertEqual(p, OwnerProfile(name: "Luiz", callMe: "Lu", pronunciation: "LOO-eez", language: "English"))
        XCTAssertEqual(p.summary, "Luiz · call me Lu")
        XCTAssertEqual(luiz.summary, "Luiz")
        XCTAssertEqual(OwnerProfile(name: "", callMe: "", pronunciation: nil, language: "English").summary,
                       "Your name and what to call you")
    }

    func testOnlyChangedFieldsAreSent() throws {
        XCTAssertTrue(ProfileUpdate.from(luiz, name: "Luiz", callMe: "", pronunciation: "", language: "English").isEmpty)
        // "Call me" equal to the name, or empty, follows the name.
        XCTAssertTrue(ProfileUpdate.from(luiz, name: " Luiz ", callMe: "Luiz", pronunciation: "", language: "English").isEmpty)
        XCTAssertEqual(ProfileUpdate.from(luiz, name: "Luiz", callMe: "Lu", pronunciation: "", language: "English"),
                       ProfileUpdate(callMe: "Lu"))
        XCTAssertEqual(ProfileUpdate.from(luiz, name: "Luiz", callMe: "", pronunciation: "", language: "Portuguese"),
                       ProfileUpdate(language: "Portuguese"))
        let lu = OwnerProfile(name: "Luiz", callMe: "Lu", pronunciation: nil, language: "English")
        XCTAssertEqual(ProfileUpdate.from(lu, name: "Luiz", callMe: "", pronunciation: "", language: "English"),
                       ProfileUpdate(callMe: ""), "clearing it goes back to the name")
        let body = try JSONEncoder().encode(ProfileUpdate(callMe: "Lu"))
        XCTAssertEqual(String(decoding: body, as: UTF8.self), #"{"call_me":"Lu"}"#)
    }
}
