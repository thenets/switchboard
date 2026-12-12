import SwiftUI
import UIKit
import XCTest
@testable import Switchboard

/// The tokens match docs/design/foundations.md and motion.md.
final class ThemeTokensTests: XCTestCase {
    private func hex(_ color: Color) -> UInt32 {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        UIColor(color).getRed(&r, green: &g, blue: &b, alpha: &a)
        func byte(_ v: CGFloat) -> UInt32 { UInt32((min(max(v, 0), 1) * 255).rounded()) }
        return byte(r) << 16 | byte(g) << 8 | byte(b)
    }

    private func assertHex(_ color: Color, _ expected: UInt32, _ name: String, line: UInt = #line) {
        XCTAssertEqual(hex(color), expected, "\(name): #\(String(hex(color), radix: 16)) ≠ #\(String(expected, radix: 16))", line: line)
    }

    func testColours() {
        assertHex(Theme.bg, 0x0E0E0E, "bg")
        assertHex(Theme.card, 0x202020, "card")
        assertHex(Theme.sheet, 0x151515, "sheet")
        assertHex(Theme.sheetCard, 0x1D1D1D, "sheetCard")
        assertHex(Theme.textPrimary, 0xEDEAE9, "textPrimary")
        assertHex(Theme.textSecondary, 0xBAB7AF, "textSecondary")
        assertHex(Theme.textTertiary, 0x7D7A75, "textTertiary")
        assertHex(Theme.textPlaceholder, 0x898983, "textPlaceholder")
        assertHex(Theme.accent, 0xD46A4D, "accent")
        assertHex(Theme.accentDot, 0xB05035, "accentDot")
        assertHex(Theme.accentNeedsLow, 0x893E2A, "accentNeedsLow")
        assertHex(Theme.link, 0x619BEA, "link")
        assertHex(Theme.separator, 0x303030, "separator")
        assertHex(Theme.cardInbound, 0x161616, "cardInbound")
        XCTAssertEqual(Theme.channelPalette.count, 9)
        assertHex(Theme.channel9, 0x9589E7, "channel9")
    }

    func testLegacyNamesPointAtTokens() {
        assertHex(Theme.background, 0x0E0E0E, "background")
        assertHex(Theme.text, 0xEDEAE9, "text")
        assertHex(Theme.secondary, 0xBAB7AF, "secondary (was #969491)")
        assertHex(Theme.accentDeep, 0x893E2A, "accentDeep")
    }

    func testBubbleUserFormulaIsNearTheSamples() {
        // Two measured samples; the formula's brightness 0.28 sits between them.
        for (channel, sample) in [(Theme.accent, UInt32(0x4C1F12)), (Theme.channel1, 0x431325)] {
            let got = hex(Theme.bubbleUser(for: channel))
            for shift in [16, 8, 0] as [UInt32] {
                let d = abs(Int((got >> shift) & 0xFF) - Int((sample >> shift) & 0xFF))
                XCTAssertLessThanOrEqual(d, 8, "#\(String(got, radix: 16)) vs #\(String(sample, radix: 16))")
            }
        }
    }

    func testTypeAndSizes() {
        XCTAssertEqual(Typography.body.size, 16)
        XCTAssertEqual(Typography.body.lineHeight, 23)
        XCTAssertEqual(Typography.bodyLarge.size, 17)
        XCTAssertEqual(Typography.transcript.lineHeight, 23.9)
        XCTAssertEqual(Typography.title.weight, .semibold)
        XCTAssertEqual(Theme.radiusCard, 20)
        XCTAssertEqual(Theme.radiusGroup, 26)
        XCTAssertEqual(Theme.radiusSheetBottom, 54)
        XCTAssertEqual(Theme.marginScreen, 16)
        XCTAssertEqual(Theme.sizeComposer, 52)
        XCTAssertEqual(Theme.sizeTabBar, CGSize(width: 302, height: 60))
    }

    func testMotion() {
        XCTAssertEqual(Motion.sheet, SpringToken(duration: 0.34, bounce: 0))
        XCTAssertEqual(Motion.cover, SpringToken(duration: 0.5, bounce: 0.15))
        XCTAssertEqual(Motion.panel, SpringToken(duration: 0.42, bounce: 0.1))
        XCTAssertEqual(Motion.zoom, SpringToken(duration: 0.4, bounce: 0.05))
        XCTAssertEqual(Motion.float, SpringToken(duration: 0.4, bounce: 0.2))
        XCTAssertEqual(Motion.list, SpringToken(duration: 0.33, bounce: 0.1))
        XCTAssertEqual(Motion.morph, SpringToken(duration: 0.2, bounce: 0))
        XCTAssertEqual(Motion.press.up, SpringToken(duration: 0.35, bounce: 0.3))
        XCTAssertEqual(Motion.press.scale, 1.15)
        XCTAssertEqual(Motion.fadeDuration, 0.18)
        XCTAssertEqual(Motion.needsPulseHalfPeriod, 1.1)
        XCTAssertEqual(Motion.panelMorph.open, SpringToken(duration: 0.43, bounce: 0.34))
        XCTAssertEqual(Motion.panelMorph.close, SpringToken(duration: 0.45, bounce: 0))
        XCTAssertEqual(Motion.shuffle.cardOut, SpringToken(duration: 0.35, bounce: 0.27))
        XCTAssertEqual(Motion.shuffle.cardIn, SpringToken(duration: 0.45, bounce: 0.18))
        XCTAssertEqual(Motion.shuffle.backScale, 0.94)
        XCTAssertEqual(Motion.slideUp.spring, SpringToken(duration: 0.39, bounce: 0.06))
        XCTAssertEqual(Motion.slideUp.scrimOpacity, 0.33)
        XCTAssertEqual(Motion.shimmer.speed, 150)
        XCTAssertEqual(Motion.shimmer.period, 2.2)
        XCTAssertNil(Motion.instant)
    }
}
