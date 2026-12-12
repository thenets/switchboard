import SwiftUI
import UIKit

// OWNER: agent "nav" (docs/design/navigation.md). The chrome around every
// screen: the top bar, the top scrim, the voice row, the tab bar (system
// on iOS 26, drawn by hand before it), Liquid Glass and the press.
//
// Every value is a token from Theme.swift (foundations.md); the values
// that belong to one glyph only (the menu strokes, the apps cells) stay
// here, as navigation.md §3.1 gives them.

// MARK: - Liquid Glass

/// Liquid Glass behind a control (foundations §3.6): the iOS 26 glass, no
/// custom shadow. Before iOS 26: the `glassFill` veil with the lit rim.
/// `fill` is kept for old call sites and only used before iOS 26.
struct Glass<S: InsettableShape>: View {
    let shape: S
    var fill: Color? = nil

    var body: some View {
        if #available(iOS 26, *) {
            Color.clear.glassEffect(.regular, in: shape)
        } else {
            GlassFallback(shape: shape, fill: fill)
        }
    }
}

/// The hand-drawn glass for iOS 18–25: a white veil over the backdrop and
/// a 1 pt rim, lit at the top (≈#5B5B5B) and faint at the bottom.
private struct GlassFallback<S: InsettableShape>: View {
    let shape: S
    var fill: Color?

    var body: some View {
        shape.fill(fill ?? Theme.glassFill)
            .overlay(shape.strokeBorder(
                LinearGradient(colors: [.white.opacity(0.28), .white.opacity(0.06), .white.opacity(0.2)],
                               startPoint: .top, endPoint: .bottom),
                lineWidth: 1))
    }
}

extension View {
    /// Liquid Glass in `shape` on a chrome control, pressed with the native
    /// interactive glass (`motion.press`). Use with `.buttonStyle(GlassPress())`.
    @ViewBuilder
    func chromeGlass<S: InsettableShape>(_ shape: S, interactive: Bool = true) -> some View {
        if #available(iOS 26, *) {
            if interactive {
                glassEffect(.regular.interactive(), in: shape)
            } else {
                glassEffect(.regular, in: shape)
            }
        } else {
            background(GlassFallback(shape: shape, fill: nil))
        }
    }
}

/// The press of a glass control (`motion.press`): on iOS 26 the
/// interactive glass grows and lightens by itself; before it, drawn by hand.
struct GlassPress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        if #available(iOS 26, *) {
            configuration.label.contentShape(Rectangle())
        } else {
            configuration.label
                .scaleEffect(configuration.isPressed ? Motion.press.scale : 1)
                .brightness(configuration.isPressed ? Motion.press.overlay : 0)
                .animation(configuration.isPressed ? Motion.press.down : Motion.press.up.animation,
                           value: configuration.isPressed)
        }
    }
}

/// `motion.press` by hand, for buttons without interactive glass: grows
/// ≈1.15× and lightens on touch down, springs back on release. Nothing
/// shrinks (foundations §4).
struct Pressable: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? Motion.press.scale : 1)
            .brightness(configuration.isPressed ? Motion.press.overlay : 0)
            .animation(configuration.isPressed ? Motion.press.down : Motion.press.up.animation,
                       value: configuration.isPressed)
    }
}

// MARK: - Logo and glyphs

/// Switchboard's logo: an orange disc with a white wave across it.
struct SwitchboardLogo: View {
    var size: CGFloat = 37

    var body: some View {
        Canvas { ctx, s in
            let w = s.width, h = s.height
            let d = w * 0.62
            ctx.fill(Path(ellipseIn: CGRect(x: (w - d) / 2 + w * 0.02, y: (h - d) / 2, width: d, height: d)),
                     with: .color(Theme.accent))
            var wave = Path()
            let y = h * 0.5
            wave.move(to: CGPoint(x: w * 0.03, y: y - h * 0.02))
            wave.addCurve(to: CGPoint(x: w * 0.5, y: y + h * 0.04),
                          control1: CGPoint(x: w * 0.2, y: y - h * 0.16),
                          control2: CGPoint(x: w * 0.33, y: y + h * 0.2))
            wave.addCurve(to: CGPoint(x: w * 0.97, y: y - h * 0.06),
                          control1: CGPoint(x: w * 0.67, y: y - h * 0.12),
                          control2: CGPoint(x: w * 0.82, y: y - h * 0.24))
            ctx.stroke(wave, with: .color(Color(hex: 0xF8F5F2)),
                       style: StrokeStyle(lineWidth: w * 0.078, lineCap: .round))
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}

/// Three cells in an L and a fourth set apart: "apps" (20.7 pt, ≈1.7 pt
/// stroke, navigation.md §3.1).
private struct AppsIcon: View {
    var body: some View {
        Canvas { ctx, s in
            let u = s.width / 20
            let style = StrokeStyle(lineWidth: 1.7 * u, lineJoin: .round)
            func sq(_ x: CGFloat, _ y: CGFloat, _ side: CGFloat) -> Path {
                Path(roundedRect: CGRect(x: x * u, y: y * u, width: side * u, height: side * u), cornerRadius: 1.8 * u)
            }
            var l = Path()
            let c: CGFloat = 5.75, x0: CGFloat = 1, y0: CGFloat = 7.5
            l.move(to: CGPoint(x: (x0 + c) * u, y: y0 * u))
            l.addLine(to: CGPoint(x: (x0 + c) * u, y: (y0 + c) * u))
            l.addLine(to: CGPoint(x: (x0 + 2 * c) * u, y: (y0 + c) * u))
            l.addLine(to: CGPoint(x: (x0 + 2 * c) * u, y: (y0 + 2 * c) * u))
            l.addLine(to: CGPoint(x: x0 * u, y: (y0 + 2 * c) * u))
            l.addLine(to: CGPoint(x: x0 * u, y: y0 * u))
            l.closeSubpath()
            l.move(to: CGPoint(x: x0 * u, y: (y0 + c) * u)); l.addLine(to: CGPoint(x: (x0 + c) * u, y: (y0 + c) * u))
            l.move(to: CGPoint(x: (x0 + c) * u, y: (y0 + c) * u)); l.addLine(to: CGPoint(x: (x0 + c) * u, y: (y0 + 2 * c) * u))
            ctx.stroke(l, with: .color(Theme.iconPrimary), style: StrokeStyle(lineWidth: 1.7 * u, lineCap: .round, lineJoin: .round))
            ctx.stroke(sq(12.2, 1, 6.8), with: .color(Theme.iconPrimary), style: style)
        }
        .frame(width: 20.7, height: 20.7)
    }
}

/// ≡: three 1.5 pt strokes 7.2 pt apart, 17.7 / 17.7 / 8.7 wide, the last
/// left-aligned (navigation.md §3.1).
private struct MenuGlyph: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 7.2 - 1.5) {
            Capsule().frame(width: 17.7, height: 1.5)
            Capsule().frame(width: 17.7, height: 1.5)
            Capsule().frame(width: 8.7, height: 1.5)
        }
        .foregroundStyle(Theme.iconPrimary)
    }
}

/// ✓— over ○—: the tasks glyph. `filled`: the ○ becomes ● (selected).
struct TasksGlyph: View {
    var filled = false

    var body: some View {
        Canvas { ctx, s in
            let u = s.width / 22
            let st = StrokeStyle(lineWidth: 1.7 * u, lineCap: .round, lineJoin: .round)
            var p = Path()
            p.move(to: CGPoint(x: 2 * u, y: 5.5 * u))
            p.addLine(to: CGPoint(x: 4.5 * u, y: 8 * u))
            p.addLine(to: CGPoint(x: 8.5 * u, y: 2.5 * u))
            p.move(to: CGPoint(x: 12 * u, y: 6 * u)); p.addLine(to: CGPoint(x: 20 * u, y: 6 * u))
            p.move(to: CGPoint(x: 12 * u, y: 16 * u)); p.addLine(to: CGPoint(x: 20 * u, y: 16 * u))
            let ring = Path(ellipseIn: CGRect(x: 2 * u, y: 13 * u, width: 6 * u, height: 6 * u))
            p.addPath(ring)
            ctx.stroke(p, with: .foreground, style: st)
            if filled { ctx.fill(ring, with: .foreground) }
        }
        .frame(width: 22, height: 22)
    }
}

/// A laptop in outline: the screen, and a base wider than it.
struct LaptopGlyph: View {
    var body: some View {
        Canvas { ctx, s in
            let u = s.width / 24
            let st = StrokeStyle(lineWidth: 1.6 * u, lineCap: .round, lineJoin: .round)
            ctx.stroke(Path(roundedRect: CGRect(x: 3.5 * u, y: 4 * u, width: 17 * u, height: 11.5 * u), cornerRadius: 1.6 * u),
                       with: .foreground, style: st)
            ctx.stroke(Path(roundedRect: CGRect(x: 1.5 * u, y: 15.5 * u, width: 21 * u, height: 3.5 * u), cornerRadius: 1.2 * u),
                       with: .foreground, style: st)
        }
        .frame(width: 22, height: 22)
    }
}

// MARK: - Top bar

/// The zoom sources the top bar offers (`motion.zoom`): the access page
/// grows out of whichever was tapped.
enum ChromeZoom {
    static let logo = "zoom-logo"
    static let apps = "zoom-apps"
}

/// Menu (or ‹ back), the logo / the channel's pill / the tab's title, and
/// the apps + account pill (navigation.md §3.1). It has no backdrop of its
/// own: `ScrimTop` sits under it. Its frame is 68 tall: the 48 pt buttons
/// sit at `topBarY` (72) below a 62 pt status bar.
struct TopBar: View {
    let tab: DuetTab
    let channel: Channel?
    /// The channel was opened from a "#channel ›" tag: ‹ back, not ≡.
    let fromTag: Bool
    let pairing: Pairing
    let zoom: Namespace.ID
    let onMenu: () -> Void
    let onBack: () -> Void
    /// Opens the access page from a zoom source (`ChromeZoom`).
    let onAccess: (String) -> Void
    let onUnpair: () -> Void

    var body: some View {
        ZStack {
            HStack(spacing: 0) {
                leftButton
                Spacer()
                rightPill
            }
            center
                .animation(Motion.fade, value: centerKey)
        }
        .padding(.horizontal, Theme.marginScreen)
        .frame(height: Self.height)
    }

    /// The bar's frame: the buttons centred at `topBarY` + 24 below a 62 pt status bar.
    static let height: CGFloat = 68

    /// SB_CHANNEL (UI tests): the channel ChatScreen shows.
    static let hook = ProcessInfo.processInfo.environment["SB_CHANNEL"].flatMap { $0.isEmpty ? nil : $0 }

    private var shownChannel: (name: String, look: SidebarLook?)? {
        guard tab == .chat else { return nil }
        if let channel { return (SidebarStore.title(channel), SidebarStore.look(channel)) }
        if let hook = Self.hook { return (hook == "demo" ? ChatDemo.channel.name : hook, nil) }
        return nil
    }

    private var centerKey: String {
        tab == .chat ? (shownChannel?.name ?? "logo") : "\(tab)"
    }

    @ViewBuilder private var leftButton: some View {
        if fromTag && shownChannel != nil {
            Button(action: onBack) {
                Image(systemName: "chevron.left")
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(Theme.iconPrimary)
                    .frame(width: Theme.sizeTopBarButton, height: Theme.sizeTopBarButton)
                    .chromeGlass(Circle())
            }
            .buttonStyle(GlassPress())
            .accessibilityLabel("Back to Everything")
            .accessibilityIdentifier("topBarBack")
        } else {
            Button(action: onMenu) {
                MenuGlyph()
                    .frame(width: Theme.sizeTopBarButton, height: Theme.sizeTopBarButton)
                    .chromeGlass(Circle())
            }
            .buttonStyle(GlassPress())
            .accessibilityLabel("Channels")
        }
    }

    @ViewBuilder private var center: some View {
        if let shown = shownChannel {
            let color = shown.look.map { Color(sidebarHex: $0.color) } ?? Theme.accent
            HStack(spacing: 9) {
                SidebarGlyph(icon: shown.look?.icon ?? "check", color: color, size: 17)
                    .frame(width: 28, height: 28)
                    .background(color.opacity(Theme.channelTintHeader), in: Circle())
                Text(shown.name)
                    .typeStyle(Typography.bodyEmphasis)
                    .foregroundStyle(Theme.textPrimary)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            .padding(.leading, 10).padding(.trailing, 18)
            .frame(height: Theme.sizeTopBarButton)
            .chromeGlass(Capsule(), interactive: false)
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("channelHeader")
            // Centred between the two side buttons (x 64 and 290), not on the screen.
            .padding(.leading, Theme.sizeTopBarButton + 8)
            .padding(.trailing, 96 + 8)
            .transition(.opacity)
        } else if tab == .chat {
            Button { onAccess(ChromeZoom.logo) } label: {
                SwitchboardLogo()
                    .frame(width: Theme.sizeLogoButton, height: Theme.sizeLogoButton)
                    .chromeGlass(Circle())
            }
            .buttonStyle(GlassPress())
            .matchedTransitionSource(id: ChromeZoom.logo, in: zoom)
            .accessibilityLabel("Switchboard")
            // Its centre sits 2 pt lower than the side buttons'.
            .offset(y: 2)
            .transition(.opacity.combined(with: .scale(scale: 0.8)))
        } else {
            Text(tab == .tasks ? "Tasks" : "Make")
                .typeStyle(Typography.pageTitle)
                .foregroundStyle(Theme.textPrimary)
                .accessibilityAddTraits(.isHeader)
                .transition(.opacity)
        }
    }

    private var rightPill: some View {
        HStack(spacing: 0) {
            Button { onAccess(ChromeZoom.apps) } label: {
                AppsIcon()
                    .frame(width: 40, height: Theme.sizeTopBarButton)
                    .overlay(alignment: .topTrailing) {
                        // The "new" badge at the glyph's top right: centre (40.7, 9) in the pill.
                        Circle().fill(Theme.accentDot)
                            .frame(width: Theme.sizeBadge, height: Theme.sizeBadge)
                            .offset(x: -1.7, y: 5)
                    }
                    .contentShape(Rectangle())
            }
            .buttonStyle(Pressable())
            .matchedTransitionSource(id: ChromeZoom.apps, in: zoom)
            .accessibilityLabel("What Switchboard has access to")
            .padding(.leading, 4)
            Spacer(minLength: 0)
            Menu {
                Text(pairing.url)
                Button("Unpair", role: .destructive, action: onUnpair)
            } label: {
                Text("L")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Theme.textPrimary)
                    .frame(width: 36, height: 36)
                    .background(Theme.card, in: Circle())
                    .overlay(Circle().strokeBorder(.white.opacity(0.08), lineWidth: 1))
            }
            .accessibilityLabel("Account")
            .padding(.trailing, 6)
        }
        .frame(width: 96, height: Theme.sizeTopBarButton)
        .chromeGlass(Capsule(), interactive: false)
    }
}

// MARK: - Top scrim

/// `scrimTop` (navigation.md §3.4): content is hidden under the top bar.
/// Opaque from the screen's top to `scrimTopSolidTo` (111), then a linear
/// fade to clear at `scrimTopClearAt` (150); no blur. While the voice row
/// shows it grows by `voiceRowShift`. Place it ignoring the top safe area.
struct ScrimTop: View {
    var shift: CGFloat = 0

    var body: some View {
        let clear = Theme.scrimTopClearAt + shift
        LinearGradient(stops: [
            .init(color: Theme.scrimTop, location: 0),
            .init(color: Theme.scrimTop, location: (Theme.scrimTopSolidTo + shift) / clear),
            .init(color: Theme.scrimTop.opacity(0), location: 1),
        ], startPoint: .top, endPoint: .bottom)
        .frame(height: clear)
        .frame(maxWidth: .infinity)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

// MARK: - Voice row

/// "Voice mode is active · mic · ×" above the top bar on every screen but
/// the main chat (README "Voice row on every screen except the main chat";
/// composer.md "Voice active outside the main chat"; navigation.md §3.6).
/// The in-chat voice bar's geometry at the top: a 250 pt glass pill, a
/// mic disc and a × disc (`sizeComposer`), `space8` apart.
struct VoiceRow: View {
    let muted: Bool
    /// Tap on the pill: back to the main chat, where the orb is.
    let onOpen: () -> Void
    let onMute: () -> Void
    let onEnd: () -> Void

    @State private var ending = false
    @Namespace private var glass

    var body: some View {
        container {
            HStack(spacing: Theme.space8) {
                Button(action: onOpen) {
                    HStack(spacing: 0) {
                        WaveGlyph(color: Theme.iconPrimary, scale: 1)
                            .frame(width: 32)
                            .padding(.leading, 12)
                        Text("Voice mode is active")
                            .font(Typography.subhead.font.weight(.medium))
                            .tracking(0.2)
                            .foregroundStyle(Theme.textPrimary)
                            .lineLimit(1)
                            .padding(.leading, 4)
                        Spacer(minLength: 0)
                    }
                    .frame(height: Theme.sizeComposer)
                    .frame(maxWidth: .infinity)
                    .contentShape(Capsule())
                    .rowGlass(Capsule(), id: "pill", in: glass)
                }
                .buttonStyle(GlassPress())
                .accessibilityLabel("Voice mode is active")
                .accessibilityHint("Shows the conversation")
                .accessibilityIdentifier("voiceRow")

                if !ending {
                    Button(action: onMute) {
                        Image(systemName: muted ? "mic.slash" : "mic")
                            .font(.system(size: Theme.glyphComposer))
                            .contentTransition(.symbolEffect(.replace))
                            .foregroundStyle(Theme.iconPrimary)
                            .frame(width: Theme.sizeComposer, height: Theme.sizeComposer)
                            .rowGlass(Circle(), id: "mic", in: glass)
                    }
                    .buttonStyle(GlassPress())
                    .accessibilityLabel(muted ? "Unmute" : "Mute")
                    .accessibilityIdentifier("voiceRowMute")

                    Button(action: end) {
                        XGlyph()
                            .stroke(Theme.warningSalmon, style: StrokeStyle(lineWidth: 1.3, lineCap: .round))
                            .frame(width: 16, height: 16)
                            .frame(width: Theme.sizeComposer, height: Theme.sizeComposer)
                            .rowGlass(Circle(), id: "end", in: glass)
                    }
                    .buttonStyle(GlassPress())
                    .accessibilityLabel("End voice conversation")
                    .accessibilityIdentifier("voiceRowEnd")
                }
            }
        }
        .padding(.horizontal, Theme.marginScreen)
        .frame(height: Theme.sizeComposer)
    }

    /// The discs merge back into the pill (`motion.morph`), then the row
    /// leaves with the conversation (`motion.panel`, by the shell).
    private func end() {
        withAnimation(Motion.morph.animation) { ending = true }
        Task {
            try? await Task.sleep(for: .seconds(Motion.morph.duration))
            onEnd()
        }
    }

    @ViewBuilder private func container<C: View>(@ViewBuilder _ content: () -> C) -> some View {
        if #available(iOS 26, *) {
            GlassEffectContainer(spacing: Theme.space8) { content() }
        } else {
            content()
        }
    }
}

private extension View {
    /// The voice row's glass: one id per shape so the discs merge into the
    /// pill inside the row's `GlassEffectContainer`.
    @ViewBuilder
    func rowGlass<S: InsettableShape>(_ shape: S, id: String, in ns: Namespace.ID) -> some View {
        if #available(iOS 26, *) {
            glassEffect(.regular.interactive(), in: shape).glassEffectID(id, in: ns)
        } else {
            background(GlassFallback(shape: shape, fill: Theme.glassField))
        }
    }
}

/// A thin ×.
private struct XGlyph: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        p.move(to: CGPoint(x: r.minX, y: r.minY)); p.addLine(to: CGPoint(x: r.maxX, y: r.maxY))
        p.move(to: CGPoint(x: r.maxX, y: r.minY)); p.addLine(to: CGPoint(x: r.minX, y: r.maxY))
        return p
    }
}

extension View {
    /// Puts the voice row above this screen while `shown`: the screen's top
    /// bar and top inset move down `voiceRowShift` (60). The row's top is at
    /// y 71 under a 62 pt status bar; it enters from under the status bar
    /// with `motion.panel` (navigation.md §3.6).
    func voiceRow(_ voice: VoiceMode, shown: Bool, onOpen: @escaping () -> Void,
                  onEnd: @escaping () -> Void) -> some View {
        modifier(VoiceRowInset(voice: voice, shown: shown, onOpen: onOpen, onEnd: onEnd))
    }
}

private struct VoiceRowInset: ViewModifier {
    let voice: VoiceMode
    let shown: Bool
    let onOpen: () -> Void
    let onEnd: () -> Void

    func body(content: Content) -> some View {
        content
            .safeAreaInset(edge: .top, spacing: 0) {
                if shown {
                    VoiceRowSlot(voice: voice, onOpen: onOpen, onEnd: onEnd)
                }
            }
            .animation(Motion.panel.animation, value: shown)
    }
}

/// The voice row in its slot above a top bar: its top at y 71 under a
/// 62 pt status bar, 50 tall, and 1 pt more, so what is under it moves
/// down exactly `voiceRowShift` (60). It enters from under the status bar.
struct VoiceRowSlot: View {
    let voice: VoiceMode
    let onOpen: () -> Void
    let onEnd: () -> Void

    var body: some View {
        VoiceRow(muted: voice.call?.muted ?? false,
                 onOpen: onOpen,
                 onMute: { voice.call?.muted.toggle() },
                 onEnd: onEnd)
            .padding(.top, Theme.voiceRowShift - Theme.sizeComposer - 1)
            .padding(.bottom, 1)
            .transition(.move(edge: .top).combined(with: .opacity))
    }
}

// MARK: - Tab bar (before iOS 26)

/// The bottom tab bar drawn by hand, for iOS 18–25 (iOS 26 uses the
/// system `TabView`): a `sizeTabBar` glass capsule with chat / tasks /
/// make and a sliding `tabSelected` capsule, and the `sizeLaptopButton`
/// circle `gapTabBarCircle` to its right (navigation.md §3.2).
struct TabBar: View {
    @Binding var tab: DuetTab
    let onSessions: () -> Void
    @Namespace private var selection

    var body: some View {
        HStack(spacing: Theme.gapTabBarCircle) {
            HStack(spacing: 0) {
                item(.chat, "Chat") { on in
                    Image(systemName: on ? "message.fill" : "message").font(.system(size: Theme.glyphBar))
                }
                item(.tasks, "Tasks") { on in
                    TasksGlyph(filled: on)
                        .overlay(alignment: .center) {
                            Circle().fill(Theme.accentDot)
                                .frame(width: Theme.sizeBadge, height: Theme.sizeBadge)
                                .offset(x: 17, y: -15)
                                .opacity(on ? 0 : 1)
                        }
                }
                item(.make, "Make") { _ in
                    Image(systemName: "square.and.pencil").font(.system(size: Theme.glyphBar))
                }
            }
            .padding(.horizontal, (Theme.sizeTabBar.height - Theme.sizeTabSelected.height) / 2 - 2)
            .padding(.vertical, (Theme.sizeTabBar.height - Theme.sizeTabSelected.height) / 2)
            .frame(width: Theme.sizeTabBar.width, height: Theme.sizeTabBar.height)
            .chromeGlass(Capsule(), interactive: false)

            Button(action: onSessions) {
                LaptopGlyph()
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: Theme.sizeLaptopButton, height: Theme.sizeLaptopButton)
                    .chromeGlass(Circle())
            }
            .buttonStyle(GlassPress())
            .accessibilityLabel("Sessions")
        }
        .padding(.horizontal, Theme.marginScreen)
        .padding(.top, Theme.gapComposerTab)
    }

    private func item<Icon: View>(_ t: DuetTab, _ label: String, @ViewBuilder icon: (Bool) -> Icon) -> some View {
        let on = tab == t
        return Button {
            withAnimation(Motion.tab.animation) { tab = t }
        } label: {
            icon(on)
                .foregroundStyle(on ? Theme.iconPrimary : Theme.iconSecondary)
                .animation(Motion.fade, value: on)
                .frame(width: Theme.sizeTabSelected.width, height: Theme.sizeTabSelected.height)
                .background {
                    if on {
                        Capsule().fill(Theme.tabSelected)
                            .overlay(Capsule().strokeBorder(.white.opacity(0.12), lineWidth: 1))
                            .matchedGeometryEffect(id: "selected", in: selection)
                    }
                }
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

// MARK: - System tab glyphs (iOS 26)

/// The tab bar's custom glyphs as images, for the system `TabView`'s tab
/// items: the tasks glyph (○ filled when selected), with the Tasks badge
/// (`accentDot`) drawn into the unselected image, since a system badge is
/// a red capsule (navigation.md §3.2: the dot hides while Tasks is selected).
@MainActor
enum TabGlyphs {
    static let tasksOn = render(TasksGlyph(filled: true).frame(width: 30, height: 30), template: true)
    static let tasksOff = render(
        TasksGlyph(filled: false)
            .foregroundStyle(Theme.iconSecondary)
            .overlay {
                Circle().fill(Theme.accentDot)
                    .frame(width: Theme.sizeBadge, height: Theme.sizeBadge)
                    .offset(x: 9, y: -9)
            }
            .frame(width: 30, height: 30),
        template: false)

    private static func render<V: View>(_ view: V, template: Bool) -> UIImage {
        let r = ImageRenderer(content: view.foregroundStyle(template ? Color.black : Theme.iconSecondary))
        r.scale = 3
        let img = r.uiImage ?? UIImage()
        return img.withRenderingMode(template ? .alwaysTemplate : .alwaysOriginal)
    }
}
