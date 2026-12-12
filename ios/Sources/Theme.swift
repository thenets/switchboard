import SwiftUI

/// The look, measured from Luiz's reference recording (docs/duet-ui.md):
/// near-black background, charcoal cards, a warm orange accent.
enum Theme {
    static let background = Color(red: 14 / 255, green: 14 / 255, blue: 14 / 255)
    static let card = Color(red: 32 / 255, green: 32 / 255, blue: 30 / 255)
    static let field = Color(red: 27 / 255, green: 27 / 255, blue: 25 / 255)
    static let bar = Color(red: 38 / 255, green: 38 / 255, blue: 38 / 255)
    static let accent = Color(red: 212 / 255, green: 106 / 255, blue: 77 / 255)
    static let accentDeep = Color(red: 140 / 255, green: 63 / 255, blue: 42 / 255)
    static let text = Color(red: 237 / 255, green: 234 / 255, blue: 233 / 255)
    static let secondary = Color(red: 150 / 255, green: 148 / 255, blue: 145 / 255)
    static let separator = Color.white.opacity(0.08)
}

/// Which bottom tab is showing.
enum DuetTab: Hashable { case chat, tasks, make }
