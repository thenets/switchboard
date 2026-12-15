import Foundation
import SQLite3

enum OpenCodeFeed {
    static func read(_ id: String) throws -> [FeedEntry] {
        let path = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".local/share/opencode/opencode.db").path
        var db: OpaquePointer?
        defer { sqlite3_close(db) }
        guard sqlite3_open_v2(path, &db, SQLITE_OPEN_READONLY, nil) == SQLITE_OK else {
            throw CocoaError(.fileReadUnknown)
        }
        let query = """
        SELECT id, type, data FROM session_message
        WHERE session_id = ? AND type IN ('user','assistant')
        ORDER BY seq DESC LIMIT 150
        """
        var statement: OpaquePointer?
        defer { sqlite3_finalize(statement) }
        guard sqlite3_prepare_v2(db, query, -1, &statement, nil) == SQLITE_OK,
              sqlite3_bind_text(statement, 1, id, -1, unsafeBitCast(-1, to: sqlite3_destructor_type.self)) == SQLITE_OK
        else { throw CocoaError(.fileReadCorruptFile) }
        var rows = [[FeedEntry]]()
        while true {
            let code = sqlite3_step(statement)
            if code == SQLITE_DONE { break }
            guard code == SQLITE_ROW else { throw CocoaError(.fileReadUnknown) }
            guard let key = sqlite3_column_text(statement, 0), let role = sqlite3_column_text(statement, 1),
                  let data = sqlite3_column_text(statement, 2),
                  let object = try? JSONSerialization.jsonObject(with: Data(bytes: data, count: Int(sqlite3_column_bytes(statement, 2)))) as? Feed.Object
            else { continue }
            rows.append(entries(String(cString: key), role: String(cString: role), object: object))
        }
        return Array(rows.reversed().flatMap { $0 }.suffix(150))
    }

    static func entries(_ id: String, role: String, object: Feed.Object) -> [FeedEntry] {
        if role == "user", let text = object["text"] as? String {
            return [FeedEntry(id: id, kind: .user, label: "You", text: text)]
        }
        guard role == "assistant", let blocks = object["content"] as? [Feed.Object] else { return [] }
        return blocks.enumerated().compactMap { index, block in
            let key = "\(id)-\(index)"
            switch block["type"] as? String {
            case "text": return FeedEntry(id: key, kind: .assistant, label: "Assistant", text: Feed.text(block["text"]))
            case "tool":
                let state = block["state"] as? Feed.Object ?? [:]
                return FeedEntry(id: key, kind: .tool, label: block["name"] as? String ?? "Tool",
                                 text: Feed.text(state["input"]), result: Feed.text(state["content"] ?? state["output"]),
                                 status: state["status"] as? String)
            default: return nil
            }
        }
    }
}
