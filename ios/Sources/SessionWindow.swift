import Foundation

/// A nil anchor follows the live tail. While reading history, keep the same
/// first row even if the stream appends rows or regroups earlier tool calls.
struct SessionWindow: Equatable {
    static let limit = 48
    private static let step = 20
    private static let margin = 8

    private struct Anchor: Equatable {
        let index: Int
        let id: String
    }
    private var anchor: Anchor?

    func range<Row: Identifiable>(in rows: [Row]) -> Range<Int> where Row.ID == String {
        let tail = max(0, rows.count - Self.limit)
        guard let anchor else { return tail..<rows.count }
        let index = rows.indices.contains(anchor.index) && rows[anchor.index].id == anchor.id
            ? anchor.index : rows.firstIndex { $0.id == anchor.id } ?? anchor.index
        let start = min(index, tail)
        return start..<min(start + Self.limit, rows.count)
    }

    mutating func hold<Row: Identifiable>(_ rows: [Row]) where Row.ID == String {
        guard anchor == nil, !rows.isEmpty else { return }
        let start = range(in: rows).lowerBound
        anchor = Anchor(index: start, id: rows[start].id)
    }

    /// Overlap adjacent pages so scrolling never removes a visible row.
    mutating func move<Row: Identifiable>(in rows: [Row], visible: Set<String>) where Row.ID == String {
        let current = range(in: rows)
        guard let first = current.first(where: { visible.contains(rows[$0].id) }),
              let last = current.last(where: { visible.contains(rows[$0].id) }) else { return }
        let older = first - current.lowerBound < Self.margin
        let newer = current.upperBound - last <= Self.margin
        guard older != newer else { return }
        let start: Int
        if older {
            start = max(0, current.lowerBound - Self.step, last + 1 - Self.limit)
        } else {
            start = min(max(0, rows.count - Self.limit), current.lowerBound + Self.step, first)
        }
        if start != current.lowerBound { anchor = Anchor(index: start, id: rows[start].id) }
    }
}
