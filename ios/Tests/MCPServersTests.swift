import XCTest
@testable import Switchboard

final class MCPServersTests: XCTestCase {
    func testAnUnauthorizedServerDecodesOmittedStateAndNullScopes() throws {
        let body = """
        {"id":"mcp-sample","name":"Sample","url":"https://tools.example.com/mcp","auth":"oauth",
         "enabled":true,"main":false,"channels":null,"auto_tools":null,"private":true}
        """
        let server = try JSONDecoder().decode(MCPServer.self, from: Data(body.utf8))
        XCTAssertFalse(server.authenticated)
        XCTAssertTrue(server.allowsPrivateHost)
        XCTAssertEqual(server.status, "Authorization needed")
        XCTAssertTrue(server.channelIDs.isEmpty)
        XCTAssertFalse(server.hasAutomaticTools)
    }

    func testSavedApprovalModesAndScopedUpdates() throws {
        let base = #"{"id":"a","name":"Test","url":"https://example.com","auth":"oauth","enabled":true,"main":true,"auto_tools":["inspect"],"approval_revision":"scope1"}"#
        let selected = try JSONDecoder().decode(MCPServer.self, from: Data(base.utf8))
        XCTAssertTrue(selected.selectedTools)
        XCTAssertTrue(selected.canReviewTools)
        XCTAssertNil(selected.policy)
        for mode in MCPApprovalMode.allCases {
            let patch = try JSONEncoder().encode(selected.policyUpdate(mode))
            var expected = ["approval_mode": mode.rawValue]
            if mode != .ask { expected["approval_revision"] = "scope1" }
            XCTAssertEqual(try JSONDecoder().decode([String: String].self, from: patch), expected)
            let body = String(base.dropLast()) + ",\"approval_mode\":\"\(mode.rawValue)\"}"
            let server = try JSONDecoder().decode(MCPServer.self, from: Data(body.utf8))
            XCTAssertEqual(server.policy, mode)
            XCTAssertEqual(server.canReviewTools, mode == .ask)
            XCTAssertEqual(server.hasAutomaticTools, mode != .ask)
        }
    }

    func testOnlyReviewedReadOnlyToolsOfferAutomaticApproval() throws {
        let body = """
        [{"name":"inspect","read_only":true,"review_token":"revision:metadata","auto_approved":true},
         {"name":"query","read_only":true},
         {"name":"mutate","read_only":false}]
        """
        let tools = try JSONDecoder().decode([MCPTool].self, from: Data(body.utf8))
        XCTAssertEqual(tools.filter(\.canApproveAutomatically).map(\.id), ["inspect"])
        XCTAssertTrue(tools[0].auto_approved == true)
        XCTAssertNil(tools[1].auto_approved)
    }

    func testIndividualApprovalEncodesItsReviewAndRevocationOmitsIt() throws {
        let encoder = JSONEncoder()
        let decoder = JSONDecoder()
        let grant = MCPToolApproval(name: "inspect", review_token: "revision:metadata")
        let allowed = try encoder.encode(MCPServerUpdate(tool_approval: grant))
        XCTAssertEqual(try decoder.decode([String: [String: String]].self, from: allowed),
                       ["tool_approval": ["name": "inspect", "review_token": "revision:metadata"]])

        let revoked = try encoder.encode(MCPServerUpdate(tool_approval: MCPToolApproval(name: "inspect")))
        XCTAssertEqual(try decoder.decode([String: [String: String]].self, from: revoked),
                       ["tool_approval": ["name": "inspect"]])
        let cleared = try encoder.encode(MCPServerUpdate(auto_tools: []))
        XCTAssertEqual(try decoder.decode([String: [String]].self, from: cleared), ["auto_tools": []])
    }

    func testOAuthSecretRequiresAClientAndTrustedHTTPSIssuer() throws {
        let issuer = "https://login.example.com/tenant"
        XCTAssertTrue(MCPServerUpdate.validOAuthCredentials(clientID: nil, clientSecret: nil, issuer: nil))
        XCTAssertTrue(MCPServerUpdate.validOAuthCredentials(clientID: "registered", clientSecret: "sample", issuer: issuer))
        XCTAssertFalse(MCPServerUpdate.validOAuthCredentials(clientID: nil, clientSecret: "sample", issuer: issuer))
        XCTAssertFalse(MCPServerUpdate.validOAuthCredentials(clientID: "registered", clientSecret: "sample", issuer: nil))
        for invalid in ["http://login.example.com", "https://user@host.example.com", "https://login.example.com?tenant=1"] {
            XCTAssertFalse(MCPServerUpdate.validOAuthCredentials(clientID: nil, clientSecret: nil, issuer: invalid))
        }

        let body = try JSONEncoder().encode(MCPServerUpdate(auth: .oauth, client_id: "registered",
                                                            client_secret: "sample", client_issuer: issuer))
        XCTAssertEqual(try JSONDecoder().decode([String: String].self, from: body), [
            "auth": "oauth", "client_id": "registered", "client_secret": "sample", "client_issuer": issuer
        ])

        let disable = try JSONEncoder().encode(MCPServerUpdate(enabled: false))
        XCTAssertEqual(try JSONDecoder().decode([String: Bool].self, from: disable), ["enabled": false])
    }

    func testOAuthCallbackForwardsTheProviderCodeOrDenial() throws {
        let accepted = try reply("switchboard://mcp-oauth/callback?state=t&code=a%2Bb%26c&iss=https%3A%2F%2Flogin.example.com%2Ftenant")
        XCTAssertEqual(accepted, ["state": "t", "code": "a+b&c", "iss": "https://login.example.com/tenant"])
        XCTAssertEqual(try reply("switchboard://mcp-oauth/callback?state=t&error=access_denied"),
                       ["state": "t", "error": "access_denied"])
    }

    func testOAuthCallbackRejectsAmbiguousOrUnrelatedLinks() {
        for callback in [
            "switchboard://pair?state=t&code=a",
            "switchboard://mcp-oauth/other?state=t&code=a",
            "switchboard://mcp-oauth/callback?state=t&state=u&code=a",
            "switchboard://mcp-oauth/callback?state=t&code=a&error=access_denied"
        ] {
            XCTAssertThrowsError(try reply(callback), callback)
        }
    }

    @MainActor
    func testPhoneLoopbackChecksStateAndRedirectsTheBrowser() async throws {
        let listener = try await MCPOAuthLoopback.start(state: "expected")
        defer { listener.stop() }
        let session = URLSession(configuration: .ephemeral, delegate: MCPDoNotFollowRedirects(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }

        let wrong = try XCTUnwrap(URL(string: MCPOAuthLoopback.redirectURI + "?state=wrong&code=example"))
        let (_, refused) = try await session.data(from: wrong)
        XCTAssertEqual((refused as? HTTPURLResponse)?.statusCode, 400)

        let correct = try XCTUnwrap(URL(string: MCPOAuthLoopback.redirectURI + "?state=expected&code=a%2Bb%26c&redirect=untrusted"))
        let (_, response) = try await session.data(from: correct)
        let http = try XCTUnwrap(response as? HTTPURLResponse)
        XCTAssertEqual(http.statusCode, 303)
        let location = try XCTUnwrap(http.value(forHTTPHeaderField: "Location"))
        XCTAssertEqual(try reply(location), ["state": "expected", "code": "a+b&c"])
        XCTAssertFalse(location.contains("untrusted"))
    }

    func testSSHWorkerCompatibilityUsesTheChannelAndServerCapabilities() throws {
        let worker = """
        {"id":"c1","name":"Worker","repo":"/sample","dir":"/sample","agent":"codex",
         "status":"idle","queued":0,"machine":"build-host"}
        """
        let local = worker.replacingOccurrences(of: #","machine":"build-host""#, with: "")
        let decoder = JSONDecoder()
        let remoteChannel = try decoder.decode(Channel.self, from: Data(worker.utf8))
        let localChannel = try decoder.decode(Channel.self, from: Data(local.utf8))
        let enabled = try decoder.decode(MCPWorkerCapabilities.self, from: Data(#"{"ssh_workers":true}"#.utf8))
        let unspecified = try decoder.decode(MCPWorkerCapabilities.self, from: Data("{}".utf8))

        XCTAssertEqual(enabled.compatibilityLabel(for: remoteChannel), "SSH worker")
        XCTAssertEqual(unspecified.compatibilityLabel(for: remoteChannel), "SSH worker requires server configuration")
        XCTAssertNil(unspecified.compatibilityLabel(for: localChannel))
    }

    private func reply(_ callback: String) throws -> [String: String] {
        let url = try XCTUnwrap(URL(string: callback))
        let payload = try JSONEncoder().encode(MCPOAuthReply(callback: url))
        return try JSONDecoder().decode([String: String].self, from: payload)
    }
}

private final class MCPDoNotFollowRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}
