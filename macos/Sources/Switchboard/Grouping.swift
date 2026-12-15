import Foundation

struct SessionGroup: Identifiable, Equatable, Sendable {
    enum Key: Hashable, Sendable {
        case channel(String)
        case project(String)
        case ungrouped
    }

    let id: Key
    let name: String
    let sessions: [LiveSession]

    static func groups(for sessions: [LiveSession]) -> [SessionGroup] {
        var roots = [String: String]()
        let buckets = Dictionary(grouping: sessions) { session -> Key in
            if let channel = session.channel, !channel.isEmpty {
                return .channel(session.channelID ?? channel)
            }
            guard let path = session.directory, path.hasPrefix("/") else { return .ungrouped }
            if let root = roots[path] { return .project(root) }
            let root = projectRoot(path)
            roots[path] = root
            return .project(root)
        }
        let projects = buckets.keys.compactMap { key -> String? in
            if case let .project(path) = key { return path }
            return nil
        }
        let byName = Dictionary(grouping: projects) { ($0 as NSString).lastPathComponent }
        return buckets.map { key, rows in
            let name: String
            switch key {
            case .channel(let id): name = rows.first?.channel ?? id
            case .project(let path):
                let leaf = (path as NSString).lastPathComponent
                name = byName[leaf]?.count == 1 ? leaf : (path as NSString).abbreviatingWithTildeInPath
            case .ungrouped: name = "Ungrouped"
            }
            return SessionGroup(id: key, name: name, sessions: rows.sorted {
                ($0.harness.rawValue, $0.title ?? "", $0.id) < ($1.harness.rawValue, $1.title ?? "", $1.id)
            })
        }.sorted {
            if $0.id == .ungrouped { return false }
            if $1.id == .ungrouped { return true }
            let order = $0.name.localizedStandardCompare($1.name)
            if order != .orderedSame { return order == .orderedAscending }
            return String(describing: $0.id) < String(describing: $1.id)
        }
    }

    private static func projectRoot(_ path: String) -> String {
        let original = URL(fileURLWithPath: path, isDirectory: true).standardizedFileURL.resolvingSymlinksInPath()
        var folder = original
        while folder.path != "/" {
            // A worktree has a .git file in place of the usual directory.
            if FileManager.default.fileExists(atPath: folder.appendingPathComponent(".git").path) {
                return folder.path
            }
            folder.deleteLastPathComponent()
        }
        return original.path
    }
}
