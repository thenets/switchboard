import Foundation

/// Folds the native item journal operations into the visible conversation feed.
/// The caller may pass only a bounded recent window; operations whose target is
/// outside that window are ignored until a complete `add` or `done` arrives.
enum Journal {
    private struct Item {
        var fields: [String: Any]
    }

    static func entries(_ records: [[String: Any]]) -> [FeedEntry] {
        var order: [String] = []
        var items: [String: Item] = [:]

        for record in records {
            guard let operation = record["op"] as? String else { continue }
            switch operation {
            case "add", "done":
                guard let fields = record["item"] as? [String: Any],
                      let id = fields["id"] as? String, !id.isEmpty else { continue }
                if items[id] == nil { order.append(id) }
                items[id] = Item(fields: fields)
            case "update":
                guard let id = record["id"] as? String,
                      var item = items[id],
                      let patch = record["patch"] as? [String: Any] else { continue }
                for (key, value) in patch {
                    if value is NSNull { item.fields.removeValue(forKey: key) }
                    else { item.fields[key] = value }
                }
                items[id] = item
            case "delta":
                guard let id = record["id"] as? String,
                      var item = items[id],
                      let field = record["field"] as? String,
                      let append = record["append"] as? String else { continue }
                let current = item.fields[field] as? String ?? ""
                item.fields[field] = current + append
                items[id] = item
            default:
                // State records and unknown future operations don't represent feed rows.
                continue
            }
        }

        return order.compactMap { id in
            guard let fields = items[id]?.fields else { return nil }
            return makeEntry(id: id, fields: fields)
        }
    }

    private static func makeEntry(id: String, fields: [String: Any]) -> FeedEntry? {
        guard let type = fields["type"] as? String else { return nil }
        let text = fields["text"] as? String ?? ""
        switch type {
        case "user_message":
            return FeedEntry(id: id, kind: .user, label: nonempty(fields["sender"] as? String) ?? "You", text: text)
        case "assistant_text":
            return FeedEntry(id: id, kind: .assistant, label: "Assistant", text: text)
        case "tool_call":
            let tool = fields["tool"] as? [String: Any] ?? [:]
            let label = nonempty(tool["title"] as? String)
                ?? nonempty(fields["title"] as? String)
                ?? nonempty(tool["name"] as? String)
                ?? "Tool"
            let input = fields["input"] as? [String: Any] ?? [:]
            let command = fields["command"] as? String ?? input["command"] as? String
            let description = input["description"] as? String
            let path = input["path"] as? String
            let body = [command, description, path].compactMap { nonempty($0) }.joined(separator: "\n")
            let outputObject = fields["output"] as? [String: Any]
            let output = (outputObject?["text"] as? String) ?? (fields["output_tail"] as? String)
            return FeedEntry(id: id, kind: .tool, label: label,
                             text: body, result: output,
                             status: fields["status"] as? String)
        case "notice", "error":
            let notice = nonempty(text) ?? (type == "error" ? "Error" : "Notice")
            return FeedEntry(id: id, kind: .notice, label: type == "error" ? "Error" : "Notice", text: notice,
                             status: fields["status"] as? String)
        default:
            // In particular, never surface thinking or system records.
            return nil
        }
    }

    private static func nonempty(_ value: String?) -> String? {
        guard let value, !value.isEmpty else { return nil }
        return value
    }
}
