import Foundation

/// The server this test build talks to: this Mac on the home network.
/// Change it in the app (gear button), or here. No authentication yet.
let defaultServer = "http://192.168.50.16:7317"

struct AgentSession: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let name: String?
    let agent: String
    let dir: String
    let status: String
    let prompt: String?
    let prompt_text: String?

    var title: String { (name?.isEmpty == false ? name! : id) }
    var folder: String { URL(fileURLWithPath: dir).lastPathComponent }
    var isLive: Bool { status != "exited" && status != "lost" }
}

struct AgentTask: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    let session: String
    let text: String
    let status: String
    let reply: String?
    let note: String?
}

struct APIError: LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

/// A thin client of the switchboard server's HTTP API.
struct API: Sendable {
    let base: String

    func sessions() async throws -> [AgentSession] {
        try await call("GET", "/sessions")
    }

    func tasks(session: String) async throws -> [AgentTask] {
        // The server lists newest first; a conversation reads oldest first.
        let list: [AgentTask]? = try await call("GET", "/tasks?session=\(session)")
        return (list ?? []).reversed()
    }

    func send(session: String, text: String) async throws {
        let _: AgentTask = try await call("POST", "/sessions/\(session)/messages", body: ["text": text])
    }

    func answer(session: String, allow: Bool) async throws {
        let _: [String: String] = try await call("POST", "/sessions/\(session)/\(allow ? "approve" : "deny")")
    }

    private func call<T: Decodable>(_ method: String, _ path: String, body: [String: String]? = nil) async throws -> T {
        guard let url = URL(string: base.trimmingCharacters(in: .whitespaces) + path) else {
            throw APIError(message: "Bad server address: \(base)")
        }
        var req = URLRequest(url: url, timeoutInterval: 8)
        req.httpMethod = method
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONEncoder().encode(body)
        }
        let (data, resp) = try await URLSession.shared.data(for: req)
        if let http = resp as? HTTPURLResponse, http.statusCode >= 300 {
            let msg = (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
            throw APIError(message: msg ?? "Server answered \(http.statusCode)")
        }
        return try JSONDecoder().decode(T.self, from: data)
    }
}
