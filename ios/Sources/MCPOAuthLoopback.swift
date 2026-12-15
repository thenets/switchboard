import Foundation
import Network

/// RFC 8252 loopback redirect for providers that require an HTTP URL.
/// The browser gets redirected back into its existing authentication
/// session. The paired Mac still exchanges the code with its PKCE verifier.
@MainActor
final class MCPOAuthLoopback {
    static let redirectURI = "http://127.0.0.1:49285/mcp/oauth/callback"
    private let listener: NWListener
    private var ready: CheckedContinuation<Void, Error>?

    private init(state: String) throws {
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: 49285)
        listener = try NWListener(using: parameters)
        listener.newConnectionHandler = { connection in
            let queue = DispatchQueue.global(qos: .userInitiated)
            connection.start(queue: queue)
            Self.read(connection, state: state, buffered: Data())
            queue.asyncAfter(deadline: .now() + 5) { connection.cancel() }
        }
    }

    static func start(state: String) async throws -> MCPOAuthLoopback {
        let callback = try MCPOAuthLoopback(state: state)
        do {
            try await withCheckedThrowingContinuation { continuation in
                callback.ready = continuation
                callback.listener.stateUpdateHandler = { [weak callback] status in
                    Task { @MainActor in
                        switch status {
                        case .ready:
                            callback?.finish(.success(()))
                        case .failed(let error):
                            callback?.finish(.failure(error))
                        case .cancelled:
                            callback?.finish(.failure(CancellationError()))
                        default:
                            break
                        }
                    }
                }
                callback.listener.start(queue: .global(qos: .userInitiated))
                DispatchQueue.main.asyncAfter(deadline: .now() + 4) { [weak callback] in
                    callback?.finish(.failure(APIError(message: "Could not open the private OAuth callback on this iPhone.")))
                }
            }
        } catch {
            callback.stop()
            throw error
        }
        return callback
    }

    func stop() { listener.cancel() }

    private func finish(_ result: Result<Void, Error>) {
        let continuation = ready
        ready = nil
        continuation?.resume(with: result)
    }

    nonisolated private static func read(_ connection: NWConnection, state: String, buffered: Data) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 4096) { data, _, ended, error in
            var request = buffered
            if let data { request.append(data) }
            let delimiter = Data([13, 10, 13, 10])
            if request.count <= 16_384, let range = request.range(of: delimiter) {
                let head = String(decoding: request[..<range.lowerBound], as: UTF8.self)
                let firstLine = head.components(separatedBy: "\r\n").first ?? ""
                let callback = Self.appCallback(for: firstLine, state: state)
                let response: String
                if let callback {
                    response = "HTTP/1.1 303 See Other\r\nLocation: \(callback.absoluteString)\r\n"
                } else {
                    response = "HTTP/1.1 400 Bad Request\r\n"
                }
                let headers = "Cache-Control: no-store\r\nReferrer-Policy: no-referrer\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
                connection.send(content: Data((response + headers).utf8),
                                completion: .contentProcessed { _ in connection.cancel() })
            } else if ended || error != nil || request.count > 16_384 {
                connection.cancel()
            } else {
                Self.read(connection, state: state, buffered: request)
            }
        }
    }

    nonisolated static func appCallback(for requestLine: String, state: String) -> URL? {
        let words = requestLine.split(separator: " ")
        guard words.count == 3, words[0] == "GET", words[1].hasPrefix("/mcp/oauth/callback?"),
              words[2] == "HTTP/1.1" || words[2] == "HTTP/1.0",
              let incoming = URLComponents(string: "http://127.0.0.1:49285" + words[1]),
              incoming.path == "/mcp/oauth/callback", incoming.fragment == nil else { return nil }
        var redirect = URLComponents()
        redirect.scheme = "switchboard"
        redirect.host = "mcp-oauth"
        redirect.path = "/callback"
        redirect.queryItems = incoming.queryItems?.filter { ["state", "code", "iss", "error"].contains($0.name) }
        guard let url = redirect.url, let reply = try? MCPOAuthReply(callback: url), reply.state == state else { return nil }
        return url
    }
}
