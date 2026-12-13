import SwiftUI
import UIKit

// The design tokens: docs/design/foundations.md (colour, type, spacing,
// radii, sizes) and docs/design/motion.md (motion). Every token keeps the
// name the docs give it, so a doc's `radiusCard` is `Theme.radiusCard` and
// its `motion.sheet` is `Motion.sheet`. The app is dark-only.
//
// A screen is built from these names only. A value that belongs to one
// component stays in that component; when a second component needs it,
// add it here (and to foundations.md) first.

extension Color {
    /// An sRGB colour from 0xRRGGBB.
    init(hex: UInt32, opacity: Double = 1) {
        self.init(
            .sRGB,
            red: Double((hex >> 16) & 0xFF) / 255,
            green: Double((hex >> 8) & 0xFF) / 255,
            blue: Double(hex & 0xFF) / 255,
            opacity: opacity
        )
    }
}

enum Theme {
    // MARK: Surfaces (foundations §3.1)

    static let bg = Color(hex: 0x0E0E0E)
    /// Chat tab only: behind the composer and tab bar. `bg` fades to it
    /// linearly between `bgBottomFadeStart` and `bgBottomFadeEnd` (pt from the top).
    static let bgBottom = Color(hex: 0x000000)
    static let bgBottomFadeStart: CGFloat = 687
    static let bgBottomFadeEnd: CGFloat = 720
    static let card = Color(hex: 0x202020)
    static let cardGrouped = Color(hex: 0x1B1B1B)
    /// The Sessions cover's cards: UIKit's secondarySystemGroupedBackground as rendered.
    static let cardSystem = Color(hex: 0x1A191C)
    static let sheet = Color(hex: 0x151515)
    static let sheetCard = Color(hex: 0x1D1D1D)
    /// Liquid Glass's veil when drawn by hand (0.075–0.08 white over the backdrop).
    static let glassFill = Color.white.opacity(0.08)
    /// The same glass on a larger shape (composer, "Add a task…", voice-row pill).
    static let glassField = Color.white.opacity(0.105)
    static let tabSelected = Color(hex: 0x252525)
    static let buttonFill = Color(hex: 0x282828)
    /// The interactive-glass highlight on `bg` (#232323 → #3F3F3F). On a sheet
    /// it lightens further (≈#606060); prefer the native `.interactive()` glass.
    static let buttonFillPressed = Color(hex: 0x3F3F3F)
    static let chip = Color(hex: 0x191919)
    static let chipStroke = Color(hex: 0x404040)
    static let rowPressed = Color(hex: 0x343434)
    /// Opaque to `scrimTopSolidTo`, then linear to clear at `scrimTopClearAt` (pt). No blur.
    static let scrimTop = Color(hex: 0x120F10)
    static let scrimTopSolidTo: CGFloat = 111
    static let scrimTopClearAt: CGFloat = 150
    static let dimSidebar = Color(hex: 0x080808, opacity: 0.60)
    static let dimMenu = Color(hex: 0x000000, opacity: 0.50)
    /// `dimSheet` is the system sheet backdrop: don't hand-roll it.
    static let scrimCover = Color(hex: 0x000000, opacity: 0.24)
    static let backdrop = Color(hex: 0x000000)
    static let onLight = Color(hex: 0xFEFEFE)
    static let onLightPressed = Color(hex: 0xB2B2B2)
    static let onLightDisabled = Color(hex: 0x6C6C6C)
    static let cardInbound = Color(hex: 0x161616)
    /// The failed tool row's fill: the same hex as `cardInbound`.
    static let failedFill = cardInbound
    /// The running panel: `bg` with a 1 px `panelRim`.
    static let panel = bg
    static let panelRim = Color(hex: 0x282828)
    /// The helpers card inside the running panel: a top-to-bottom gradient, 1 px top rim.
    static let panelHelpersTop = Color(hex: 0x1C1C1C)
    static let panelHelpersBottom = Color(hex: 0x212121)
    static let panelHelpersRim = Color(hex: 0x2F2F2F)
    static let codeBlock = Color(hex: 0x1D1D1B)
    static let codeBlockRim = Color(hex: 0x3E3E3C)
    static let codeInline = Color(hex: 0x242424)
    static let segmentTrack = sheetCard
    static let segmentThumb = Color(hex: 0x434341)
    static let rowSession = Color(hex: 0x262528)

    // MARK: Text (foundations §3.1)

    static let textPrimary = Color(hex: 0xEDEAE9)
    static let textOnSheetTitle = Color(hex: 0xFFFFFF)
    static let textSecondary = Color(hex: 0xBAB7AF)
    /// UIKit's secondaryLabel: the Sessions cover's section labels only.
    static let textSystemSecondary = Color(hex: 0x87868B)
    static let textTertiary = Color(hex: 0x7D7A75)
    static let textPlaceholder = Color(hex: 0x898983)
    static let textDictating = Color(hex: 0x97948E)
    static let textDisabled = Color(hex: 0x555555)
    static let textDimmedSecondary = Color(hex: 0x91918F)
    /// Native transcript meta (timers, "Thought for …"): the same hex as `textPlaceholder`.
    static let textMuted = textPlaceholder

    // MARK: Icon tints (aliases of the text tokens)

    static let iconPrimary = textPrimary
    static let iconSecondary = textSecondary
    static let iconTertiary = textTertiary
    static let iconOnLight = bg

    // MARK: Separators and lines

    /// Grouped-list separators: draw `separatorPixels` device pixels tall
    /// (`2 / displayScale`, 0.67 pt on a 3× phone).
    static let separator = Color(hex: 0x303030)
    static let separatorPixels: CGFloat = 2
    static let separatorStrong = Color(hex: 0x353535)
    static let separatorStrongWidth: CGFloat = 1
    /// A 1 pt sine: period `dividerWavyPeriod`, `dividerWavyAmplitude` peak to peak.
    static let dividerWavy = Color(hex: 0x3B3B3B)
    static let dividerWavyPeriod: CGFloat = 16
    static let dividerWavyAmplitude: CGFloat = 3.7
    /// 1 pt dashed (≈3 on / 2–3 off): `dashedRing` on `cardGrouped`, `dashedRingOnBg` on `bg`.
    static let dashedRing = Color(hex: 0x6B6B6B)
    static let dashedRingOnBg = Color(hex: 0x3C3C3C)
    static let dashedRingDash: [CGFloat] = [3, 2.5]

    // MARK: Accent and states

    static let accent = Color(hex: 0xD46A4D)
    static let accentBright = Color(hex: 0xEA754F)
    static let accentDot = Color(hex: 0xB05035)
    static let accentNeedsLow = Color(hex: 0x893E2A)
    static let accentNeedsHigh = accentDot
    static let link = Color(hex: 0x619BEA)
    /// The link underline's opacity over `link`.
    static let linkUnderlineOpacity: Double = 0.45
    static let success = Color(hex: 0x4AB645)
    /// The context menu's Delete. Implemented as the system red (#FD4B51 measured).
    static let destructive = Color.red
    static let warningSalmon = Color(hex: 0xDE8481)
    static let danger = Color(hex: 0xE87174)
    static let running = Color(hex: 0x4A8BE1)
    static let diffAdd = Color(hex: 0x2BCE41)
    static let online = Color(hex: 0x008700)
    static let codeString = Color(hex: 0x90E15B)
    static let codeKeyword = Color(hex: 0xF0A057)
    /// A lost machine's row and its sessions' rows (sessions.md §6d): waiting, not failed.
    static let staleOpacity: Double = 0.5
    /// The sheet grabber's fill (`sizeGrabber`). The page grabber is `textTertiary`.
    static let grabber = Color(hex: 0x504F54)

    // MARK: Brand: the Voice Prompt identity (foundations §3.9)
    // The mark's colours (VoicePromptMark). Lime is voice and live: the
    // mark's chevron and cursor, its bars while listening. It does not
    // replace `accent`, which still marks "needs you".

    /// The app icon's background.
    static let brandVoid = Color(hex: 0x0D1014)
    /// The mark's bars and the wordmark.
    static let brandPaper = Color(hex: 0xECEFF3)
    static let brandMist = Color(hex: 0xA4ADBA)
    static let brandLime = Color(hex: 0xC5F03C)
    /// Lime on a light surface (the white talk button).
    static let brandLimeDeep = Color(hex: 0x5F8000)
    /// The bright head of a working column.
    static let brandLimeHead = Color(hex: 0xF2FFD2)

    // MARK: Channel colours

    static let channel1 = Color(hex: 0xE56E9A)  // pink
    static let channel2 = Color(hex: 0xE8C3C6)  // blush
    static let channel3 = Color(hex: 0xE7BFAB)  // peach
    static let channel4 = Color(hex: 0xD58700)  // amber
    static let channel5 = Color(hex: 0x4AB645)  // green
    static let channel6 = Color(hex: 0x31B281)  // teal
    static let channel7 = Color(hex: 0xBCCADA)  // slate
    static let channel8 = Color(hex: 0x619BE9)  // blue
    static let channel9 = Color(hex: 0x9589E7)  // violet
    static let channelPalette = [channel1, channel2, channel3, channel4, channel5, channel6, channel7, channel8, channel9]
    /// A channel's icon disc or tile: its colour at this opacity over the surface.
    static let channelTintHeader: Double = 0.12
    static let channelTintDuotone: Double = 0.25
    static let channelTintSidebar: Double = 0.30

    /// The main channel's user bubble (from `accent`), as measured.
    static let bubbleUserMain = Color(hex: 0x4C1F12)

    /// A channel's user bubble: the channel colour's hue, saturation × 1.25
    /// (capped at 1), HSB brightness 0.28.
    static func bubbleUser(for channel: Color) -> Color {
        var h: CGFloat = 0, s: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        UIColor(channel).getHue(&h, saturation: &s, brightness: &b, alpha: &a)
        return Color(hue: Double(h), saturation: Double(min(1, s * 1.25)), brightness: 0.28)
    }

    // MARK: Legacy names
    // Older call sites use these; each points at its token, so a value
    // changes in one place. New code uses the token names.

    static let background = bg
    static let text = textPrimary
    static let secondary = textSecondary
    /// Was #8C3F2A: within 3 levels of `accentNeedsLow`.
    static let accentDeep = accentNeedsLow
    /// Was #1B1B19. The composer is glass (`glassField`); grouped lists use
    /// `cardGrouped`, sheet fields `sheetCard`.
    static let field = cardGrouped
    /// No token: bars are glass (`glassFill`). Kept until Phase B rebuilds the bars.
    static let bar = Color(hex: 0x262626)

    // MARK: Spacing (foundations §3.3): a 4 pt grid

    static let space2: CGFloat = 2
    static let space4: CGFloat = 4
    static let space8: CGFloat = 8
    static let space12: CGFloat = 12
    static let space16: CGFloat = 16
    static let space20: CGFloat = 20
    static let space24: CGFloat = 24
    static let space28: CGFloat = 28
    static let space32: CGFloat = 32

    static let marginScreen: CGFloat = 16
    static let marginSheet: CGFloat = 8
    static let marginInSheet: CGFloat = 16
    static let marginKeyboard: CGFloat = 8
    static let cardPadH: CGFloat = 15
    static let cardPadV: CGFloat = 9.5
    static let groupPadH: CGFloat = 16
    static let gapRun: CGFloat = 2
    static let gapSameReply: CGFloat = 4
    static let gapMessages: CGFloat = 28
    static let gapComposerTab: CGFloat = 12
    static let gapChips: CGFloat = 8
    static let gapTabBarCircle: CGFloat = 8
    static let topBarY: CGFloat = 72
    static let voiceRowShift: CGFloat = 60
    static let bottomInset: CGFloat = 34

    // MARK: Radii (foundations §3.4): continuous corners

    static let radiusSmall: CGFloat = 4
    static let radiusTile: CGFloat = 9
    static let radiusThumb: CGFloat = 11
    static let radiusHint: CGFloat = 16
    static let radiusFloating: CGFloat = 18
    /// Bubbles cap it at height ÷ 2.
    static let radiusCard: CGFloat = 20
    static let radiusBubbleJoin: CGFloat = 6
    static let radiusGroup: CGFloat = 26
    static let radiusSheetTop: CGFloat = 38
    static let radiusSheetBottom: CGFloat = radiusDisplay - marginSheet
    static let radiusDisplay: CGFloat = 62
    // `capsule` is height ÷ 2 (`Capsule()`); `circle` is `Circle()`.

    // MARK: Sizes (foundations §3.5)

    static let sizeTopBarButton: CGFloat = 48
    static let sizeLogoButton: CGFloat = 64
    static let sizeBigLogo: CGFloat = 96
    static let sizeComposer: CGFloat = 52
    /// Two 98 pt segments, Chat and Tasks, inset 4 + 2 (TN-501: was 302,
    /// three segments, with Make).
    static let sizeTabBar = CGSize(width: 204, height: 60)
    /// The tab bar's selected capsule, inset 4 / 6.
    static let sizeTabSelected = CGSize(width: 98, height: 48)
    static let sizeLaptopButton: CGFloat = 60
    static let sizeSheetButton: CGFloat = 44
    static let sizeSheetPill: CGFloat = 38
    static let sizeSmallButton: CGFloat = 36
    /// Fill `grabber`, `grabberTopGap` below the sheet top.
    static let sizeGrabber = CGSize(width: 57, height: 4)
    static let grabberTopGap: CGFloat = 6
    /// Fill `textTertiary`, at y `grabberPageY`.
    static let sizeGrabberPage = CGSize(width: 36, height: 5)
    static let grabberPageY: CGFloat = 66
    static let sizeToolRow: CGFloat = 44
    static let sizeOpenButton: CGFloat = 46.7
    static let sizeBadge: CGFloat = 8
    /// Glyphs: top bar and tab bar 20, composer 17–18, sheet rows 14, inline 12–13.
    static let glyphBar: CGFloat = 20
    static let glyphComposer: CGFloat = 18
    static let glyphRow: CGFloat = 14
}

// MARK: - Typography (foundations §3.2)

/// One type style: the system font (SF Pro, standard width) at a size and
/// weight, and the line pitch the recording measured where it gives one.
struct TypeStyle: Equatable, Sendable {
    let size: CGFloat
    let weight: Font.Weight
    /// Baseline to baseline, in pt; nil where the docs give none.
    let lineHeight: CGFloat?
    var monospaced = false

    var font: Font {
        .system(size: size, weight: weight, design: monospaced ? .monospaced : .default)
    }

    var uiFont: UIFont {
        monospaced
            ? .monospacedSystemFont(ofSize: size, weight: weight.uiWeight)
            : .systemFont(ofSize: size, weight: weight.uiWeight)
    }

    /// The extra leading that makes the font's natural line height the measured pitch.
    var lineSpacing: CGFloat {
        guard let lineHeight else { return 0 }
        return max(0, lineHeight - uiFont.lineHeight)
    }
}

/// The type scale, with the docs' names: `Typography.body` is `body`.
enum Typography {
    static let title = TypeStyle(size: 20, weight: .semibold, lineHeight: 26.8)
    static let titleMedium = TypeStyle(size: 20, weight: .medium, lineHeight: nil)
    static let pageTitle = TypeStyle(size: 18, weight: .semibold, lineHeight: nil)
    static let rowTitleLarge = TypeStyle(size: 18, weight: .medium, lineHeight: nil)
    static let headline = TypeStyle(size: 17, weight: .semibold, lineHeight: nil)
    static let bodyLarge = TypeStyle(size: 17, weight: .regular, lineHeight: 23.6)
    /// Chat cards and bubbles: 16 / 23, paragraph gap +`bodyParagraphGap`.
    static let body = TypeStyle(size: 16, weight: .regular, lineHeight: 23)
    static let bodyParagraphGap: CGFloat = 12
    static let bodyEmphasis = TypeStyle(size: 16, weight: .medium, lineHeight: nil)
    static let bodyStrong = TypeStyle(size: 16, weight: .semibold, lineHeight: nil)
    /// Drawn in `Theme.textSecondary`.
    static let sectionLabel = TypeStyle(size: 16, weight: .regular, lineHeight: nil)
    /// 20.5–21.3 measured.
    static let callout = TypeStyle(size: 15, weight: .regular, lineHeight: 21)
    static let calloutEmphasis = TypeStyle(size: 15, weight: .medium, lineHeight: nil)
    static let subhead = TypeStyle(size: 14, weight: .regular, lineHeight: 18.5)
    static let footnote = TypeStyle(size: 13, weight: .regular, lineHeight: 18.3)
    static let footnoteEmphasis = TypeStyle(size: 13, weight: .semibold, lineHeight: nil)
    static let caption = TypeStyle(size: 12, weight: .regular, lineHeight: 18)
    static let caption2 = TypeStyle(size: 11, weight: .regular, lineHeight: nil)
    /// The floating card's preview prose (the session page at ≈0.36×).
    static let micro = TypeStyle(size: 6.3, weight: .regular, lineHeight: 8.5)
    static let transcript = TypeStyle(size: 17, weight: .regular, lineHeight: 23.9)
    /// Row pitch `Theme.sizeToolRow`.
    static let toolLabel = TypeStyle(size: 16, weight: .regular, lineHeight: nil)
    /// Inline code on the session page / transcript (on `codeInline`).
    static let mono = TypeStyle(size: 15, weight: .regular, lineHeight: nil, monospaced: true)
    /// Inline code in chat (on `cardGrouped`).
    static let monoChat = TypeStyle(size: 14, weight: .regular, lineHeight: nil, monospaced: true)
    static let monoCode = TypeStyle(size: 13, weight: .regular, lineHeight: 16.2, monospaced: true)
}

extension Font.Weight {
    var uiWeight: UIFont.Weight {
        switch self {
        case .ultraLight: .ultraLight
        case .thin: .thin
        case .light: .light
        case .medium: .medium
        case .semibold: .semibold
        case .bold: .bold
        case .heavy: .heavy
        case .black: .black
        default: .regular
        }
    }
}

extension View {
    /// Sets a type style's font and line pitch.
    func typeStyle(_ style: TypeStyle) -> some View {
        font(style.font).lineSpacing(style.lineSpacing)
    }
}

// MARK: - Motion (motion.md §2, foundations §6)

/// A `.spring(duration:bounce:)`, kept as numbers so it can be checked.
struct SpringToken: Equatable, Sendable {
    let duration: Double
    let bounce: Double
    var animation: Animation { .spring(duration: duration, bounce: bounce) }
}

/// The motion tokens: `Motion.sheet` is `motion.sheet`. Where the system
/// has the component (sheets, zoom, tabs, keyboard, glass press, menus),
/// use the system API; these springs are for building it by hand.
enum Motion {
    /// Floating sheets, by hand. Prefer the system `.sheet`.
    static let sheet = SpringToken(duration: 0.34, bounce: 0)
    /// Full-screen covers (Sessions).
    static let cover = SpringToken(duration: 0.5, bounce: 0.15)
    /// Large panel moves: sidebar, tab paging, the enlarged modal, the voice row.
    static let panel = SpringToken(duration: 0.42, bounce: 0.1)
    /// Grows from a source, by hand. Prefer `.navigationTransition(.zoom)`.
    static let zoom = SpringToken(duration: 0.4, bounce: 0.05)
    /// The tab bar's selection capsule, by hand.
    static let tab = SpringToken(duration: 0.5, bounce: 0.15)
    /// The floating needs-you card.
    static let float = SpringToken(duration: 0.4, bounce: 0.2)
    /// List inserts and removals; inserted rows fade in place over `listInsertFade`.
    static let list = SpringToken(duration: 0.33, bounce: 0.1)
    static let listInsertFade: Double = 0.2
    /// A control changing shape, inside a `GlassEffectContainer`.
    static let morph = SpringToken(duration: 0.2, bounce: 0)
    /// What rides on the keyboard, if it must be animated by hand.
    static let keyboard = SpringToken(duration: 0.26, bounce: 0)

    /// Content swapped in place.
    static let fadeDuration: Double = 0.18
    static var fade: Animation { .easeOut(duration: fadeDuration) }

    /// Glass press by hand (native `.interactive()` glass does this): down
    /// `downDuration` ease-out to `scale` with a white `overlay`, up on `up`.
    enum press {
        static let downDuration: Double = 0.07
        static let scale: CGFloat = 1.15
        static let overlay: Double = 0.15
        static let up = SpringToken(duration: 0.35, bounce: 0.3)
        static var down: Animation { .easeOut(duration: downDuration) }
    }

    /// "Needs you": between `accentNeedsLow` and `accentNeedsHigh`, a 2.2 s period.
    static let needsPulseHalfPeriod: Double = 1.1
    static var needsPulse: Animation {
        .easeInOut(duration: needsPulseHalfPeriod).repeatForever(autoreverses: true)
    }

    /// The voice orb's dim ↔ bright.
    static let orbColorDuration: Double = 1.6
    static var orbColor: Animation { .easeOut(duration: orbColorDuration) }

    /// Hand-drawn shapes step to a new variant this often, no interpolation.
    static let boilInterval: Double = 1.0 / 12

    /// The running panel: opens with a visible bounce, closes flat.
    enum panelMorph {
        static let open = SpringToken(duration: 0.43, bounce: 0.34)
        static let close = SpringToken(duration: 0.45, bounce: 0)
    }

    /// The floating card's ‹ › shuffle. The back card waits at
    /// `backScale`, `backOffsetY` lower, tilted `backTilt` degrees.
    enum shuffle {
        static let cardOut = SpringToken(duration: 0.35, bounce: 0.27)
        static let cardIn = SpringToken(duration: 0.45, bounce: 0.18)
        static let backScale: CGFloat = 0.94
        static let backOffsetY: CGFloat = 10
        static let backTilt: Double = 1.5
    }

    /// The session page with no source card: slides up over a black scrim
    /// that rises to `scrimOpacity` on the same curve; no backdrop scale.
    enum slideUp {
        static let spring = SpringToken(duration: 0.39, bounce: 0.06)
        static let scrimOpacity: Double = 0.33
        static var animation: Animation { spring.animation }
    }

    /// A highlight band swept linearly across running text.
    enum shimmer {
        static let speed: CGFloat = 150  // pt/s
        static let period: Double = 2.2
        static var animation: Animation { .linear(duration: period).repeatForever(autoreverses: false) }
    }

    /// No animation: `withAnimation(Motion.instant)` or `.transaction { $0.animation = nil }`.
    static let instant: Animation? = nil
}

/// Which bottom tab is showing.
enum DuetTab: String, CaseIterable, Hashable {
    case chat, tasks, sessions

    /// A tab from a saved or passed-in name (`SB_TAB`, a link): an unknown
    /// one, such as "make" from before TN-501 removed that tab, is Chat.
    init(saved name: String?) {
        self = name.flatMap(DuetTab.init(rawValue:)) ?? .chat
    }
}
