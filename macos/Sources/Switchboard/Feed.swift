import Foundation

enum FeedSource: Hashable, Sendable {
    case claude(URL), codex(URL), journal(URL), openCode(String)

    var modified: Date? {
        switch self {
        case .claude(let url), .codex(let url), .journal(let url):
            return try? url.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate
        case .openCode: return nil
        }
    }
}

struct FeedEntry: Identifiable, Equatable, Sendable {
    enum Kind: Sendable { case user, assistant, tool, notice }
    let id: String
    let kind: Kind
    var label: String
    var text: String
    var result: String? = nil
    var status: String? = nil
}

enum Feed {
    typealias Object = [String: Any]

    static func read(_ source: FeedSource) throws -> [FeedEntry] {
        if case .openCode(let id) = source { return try OpenCodeFeed.read(id) }
        let url: URL
        switch source {
        case .claude(let file), .codex(let file), .journal(let file): url = file
        case .openCode: return []
        }
        let file = try FileHandle(forReadingFrom: url)
        defer { try? file.close() }
        let size = try file.seekToEnd()
        let limit: UInt64 = 4 * 1024 * 1024
        try file.seek(toOffset: size > limit ? size - limit : 0)
        let bytes = try file.read(upToCount: Int(limit)) ?? Data()
        let records = bytes.split(separator: 10).compactMap { try? JSONSerialization.jsonObject(with: $0) as? Object }
        let entries: [FeedEntry]
        switch source {
        case .journal: entries = Journal.entries(records)
        case .claude: entries = claude(records)
        case .codex: entries = codex(records)
        case .openCode: return []
        }
        return Array(entries.suffix(150))
    }

    static func text(_ value: Any?) -> String {
        if let string = value as? String { return string }
        if let blocks = value as? [Object] {
            return blocks.compactMap { $0["text"] as? String }.joined(separator: "\n")
        }
        guard let value, JSONSerialization.isValidJSONObject(value),
              let data = try? JSONSerialization.data(withJSONObject: value, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
        else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    private struct Builder {
        var entries = [FeedEntry]()
        var calls = [String: Int]()
        mutating func message(_ id: String, _ kind: FeedEntry.Kind, _ body: String) {
            guard !body.isEmpty else { return }
            entries.append(FeedEntry(id: id, kind: kind, label: kind == .user ? "You" : "Assistant", text: body))
        }
        mutating func call(_ id: String, name: String?, input: Any?) {
            guard calls[id] == nil else { return }
            calls[id] = entries.count
            entries.append(FeedEntry(id: id, kind: .tool, label: name ?? "Tool", text: Feed.text(input)))
        }
        mutating func result(_ id: String, output: Any?, failed: Bool = false) {
            guard let index = calls[id] else { return }
            entries[index].result = Feed.text(output)
            entries[index].status = failed ? "Failed" : "Returned"
        }
    }

    static func claude(_ records: [Object]) -> [FeedEntry] {
        var feed = Builder()
        for (index, record) in records.enumerated() {
            guard let role = record["type"] as? String, role == "user" || role == "assistant",
                  record["isMeta"] as? Bool != true, record["isSidechain"] as? Bool != true,
                  let message = record["message"] as? Object else { continue }
            let id = record["uuid"] as? String ?? String(index)
            let kind: FeedEntry.Kind = role == "user" ? .user : .assistant
            if let body = message["content"] as? String { feed.message(id, kind, body) }
            for (n, block) in (message["content"] as? [Object] ?? []).enumerated() {
                switch block["type"] as? String {
                case "text": feed.message("\(id)-\(n)", kind, text(block["text"]))
                case "tool_use":
                    if let call = block["id"] as? String {
                        feed.call(call, name: block["name"] as? String, input: block["input"])
                    }
                case "tool_result":
                    if let call = block["tool_use_id"] as? String {
                        feed.result(call, output: block["content"], failed: block["is_error"] as? Bool == true)
                    }
                default: continue
                }
            }
        }
        return feed.entries
    }

    static func codex(_ records: [Object]) -> [FeedEntry] {
        var feed = Builder()
        for (index, record) in records.enumerated() {
            guard let payload = record["payload"] as? Object else { continue }
            let id = (record["timestamp"] as? String ?? "") + "-\(index)"
            let type = payload["type"] as? String
            if record["type"] as? String == "event_msg" {
                if type == "user_message" { feed.message(id, .user, text(payload["message"])) }
                if type == "item_completed", let item = payload["item"] as? Object,
                   item["type"] as? String == "UserMessage" {
                    feed.message(id, .user, text(item["content"]))
                }
                continue
            }
            guard record["type"] as? String == "response_item" else { continue }
            let call = payload["call_id"] as? String ?? id
            switch type {
            case "message" where payload["role"] as? String == "assistant":
                feed.message(id, .assistant, text(payload["content"]))
            case "function_call", "custom_tool_call":
                feed.call(call, name: payload["name"] as? String, input: payload["arguments"] ?? payload["input"])
            case "function_call_output", "custom_tool_call_output":
                feed.result(call, output: payload["output"])
            default: continue
            }
        }
        return feed.entries
    }
}
