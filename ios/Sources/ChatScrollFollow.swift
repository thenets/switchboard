import Foundation

struct ChatScrollFollow {
    struct Geometry: Equatable {
        var gap: CGFloat
        var contentHeight: CGFloat
        var containerHeight: CGFloat
        var topInset: CGFloat
        var bottomInset: CGFloat
    }

    private(set) var following = true

    /// Only layout changes need a nonanimated correction. Offset changes can
    /// arrive before the scroll phase changes, even on the first drag frame.
    mutating func update(from old: Geometry, to now: Geometry) -> Bool {
        if now.gap <= 1 {
            following = true
            return false
        }
        if now.contentHeight != old.contentHeight || now.containerHeight != old.containerHeight
            || now.topInset != old.topInset || now.bottomInset != old.bottomInset {
            return following
        }

        // Moving toward the end includes the animated jump. Only movement
        // away from the end can cancel following.
        if now.gap > old.gap && now.gap > 40 {
            following = false
        } else if now.gap < old.gap && now.gap <= 40 {
            following = true
        }
        return false
    }

    mutating func jumpToLatest() {
        following = true
    }
}
