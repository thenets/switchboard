import SwiftUI

// The Voice Prompt mark (foundations §3.9): a command chevron, three voice
// bars and a cursor, in a 100 × 100 box. It is drawn, not a bitmap, so it
// moves with what Switchboard is doing: idle, listening, working, replying.
// Geometry, colours and timings are the identity's (its Main and Motion
// boards); each CSS keyframe is rebuilt below with the same curve.

/// What the mark shows.
enum MarkState: String, CaseIterable, Sendable {
    /// The cursor blinks once a second; the bars breathe, out of step.
    case idle
    /// The bars turn lime and follow his voice; the chevron leans forward.
    case listening
    /// Each bar becomes a falling column of lime characters; the cursor
    /// blinks fast.
    case working
    /// White bars move with the spoken reply.
    case replying

    /// A call's phase: his turn is listening, a reply on its way is
    /// working, the reply read aloud is replying; the rest is idle.
    init(phase: CallController.Phase) {
        switch phase {
        case .listening, .asking: self = .listening
        case .sending, .waiting: self = .working
        case .speaking: self = .replying
        case .connecting, .muted, .ended: self = .idle
        }
    }

    /// The voice orb's mood (the composer's demo drives it without a call).
    init(mood: OrbMood) {
        switch mood {
        case .listening: self = .listening
        case .thinking: self = .working
        case .speaking: self = .replying
        case .connecting, .muted: self = .idle
        }
    }

    /// A session's status from the server: busy is working.
    init(sessionStatus: String?) {
        self = ["busy", "running", "starting"].contains(sessionStatus ?? "") ? .working : .idle
    }

    /// SB_MARK_STATE=idle|listening|working|replying: every mark that
    /// follows a state holds this one (screenshots).
    static func fromEnvironment(_ env: [String: String] = ProcessInfo.processInfo.environment) -> MarkState? {
        env["SB_MARK_STATE"].flatMap(MarkState.init(rawValue:))
    }

    static let hook = fromEnvironment()
}

/// The mark's colours: chevron and cursor, bars, bars while listening.
struct MarkPalette: Equatable, Sendable {
    var accent: Color
    var bars: Color
    var listening: Color
    var head: Color

    /// Lime on dark: the primary mark.
    static let brand = MarkPalette(accent: Theme.brandLime, bars: Theme.brandPaper,
                                   listening: Theme.brandLime, head: Theme.brandLimeHead)
    /// On a light surface: deep lime and void.
    static let onLight = MarkPalette(accent: Theme.brandLimeDeep, bars: Theme.brandVoid,
                                     listening: Theme.brandLimeDeep, head: Theme.brandVoid)
}

/// The mark's shapes in its 100 × 100 box.
enum MarkGeometry {
    static let box: CGFloat = 100
    static let chevron = [CGPoint(x: 14, y: 32), CGPoint(x: 30, y: 50), CGPoint(x: 14, y: 68)]
    static let chevronWidth: CGFloat = 9
    static let bars = [CGRect(x: 40, y: 38, width: 8, height: 24),
                       CGRect(x: 54, y: 24, width: 8, height: 52),
                       CGRect(x: 68, y: 34, width: 8, height: 32)]
    static let barRadius: CGFloat = 4
    static let cursor = CGRect(x: 82, y: 40, width: 9, height: 20)
    static let cursorRadius: CGFloat = 2
    /// Working: a 3 × 4 grid of characters over the bars.
    static let glyphColumns: [CGFloat] = [44, 58, 72]
    static let glyphRows: [CGFloat] = [30, 43, 56, 69]
    static let glyphSize: CGFloat = 13
}

/// The mark's motion, as pure functions of time (and the audio level).
enum MarkMotion {
    /// Colour and opacity changes between states (CSS `transition: .3s`).
    static let transition: Double = 0.3
    /// Idle: the cursor's blink and the bars' breath.
    static let idleBlink: Double = 1.1
    static let breathe: Double = 3.6
    static let breatheDelays: [Double] = [0, -1.2, -2.4]
    static let breatheRange: ClosedRange<Double> = 0.8...1
    /// Listening: each bar's period, alternating, and the chevron's lean.
    static let talkDurations: [Double] = [0.46, 0.58, 0.39]
    static let talkDelays: [Double] = [0, -0.2, -0.1]
    static let talkRange: ClosedRange<Double> = 0.35...1.25
    static let lean: Double = 0.9
    static let leanDistance: Double = 3
    /// Working: the fast blink, and the dimmed chevron (also replying).
    static let workBlink: Double = 0.5
    static let dimChevron: Double = 0.45
    /// Replying: each bar's period, alternating.
    static let speakDurations: [Double] = [0.8, 1.05, 0.7]
    static let speakDelays: [Double] = [0, -0.4, -0.2]
    static let speakRange: ClosedRange<Double> = 0.55...1.05
    /// How much of a bar's swing the level keeps when it follows real audio:
    /// the level sets the height, the bar's own rhythm moves it within it.
    static let followRhythm: Double = 0.35

    // MARK: curves

    /// CSS `cubic-bezier(x1, y1, x2, y2)` at progress `x` (0...1).
    static func cubicBezier(_ x: Double, _ x1: Double, _ y1: Double, _ x2: Double, _ y2: Double) -> Double {
        if x <= 0 { return 0 }
        if x >= 1 { return 1 }
        func bx(_ t: Double) -> Double { 3 * x1 * t * (1 - t) * (1 - t) + 3 * x2 * t * t * (1 - t) + t * t * t }
        func by(_ t: Double) -> Double { 3 * y1 * t * (1 - t) * (1 - t) + 3 * y2 * t * t * (1 - t) + t * t * t }
        var lo = 0.0, hi = 1.0, t = x
        for _ in 0..<30 {
            t = (lo + hi) / 2
            if bx(t) < x { lo = t } else { hi = t }
        }
        return by(t)
    }

    /// CSS `ease-in-out`.
    static func easeInOut(_ x: Double) -> Double { cubicBezier(x, 0.42, 0, 0.58, 1) }
    /// CSS `ease` (a transition's default).
    static func ease(_ x: Double) -> Double { cubicBezier(x, 0.25, 0.1, 0.25, 1) }

    /// Where an animation of `duration` that began `delay` seconds after
    /// time zero is in its cycle (0..<1), and which cycle.
    static func cycle(_ t: Double, duration: Double, delay: Double) -> (Double, Int) {
        let k = (t - delay) / duration
        let n = floor(k)
        return (k - n, Int(n))
    }

    /// `0%, 100% { a } 50% { b }`, ease-in-out on each half.
    static func pingPong(_ t: Double, duration: Double, delay: Double = 0, _ a: Double, _ b: Double) -> Double {
        let (p, _) = cycle(t, duration: duration, delay: delay)
        return p < 0.5 ? a + (b - a) * easeInOut(p * 2) : b + (a - b) * easeInOut((p - 0.5) * 2)
    }

    /// `0% { a } 100% { b }` with `alternate`, ease-in-out.
    static func alternate(_ t: Double, duration: Double, delay: Double, _ a: Double, _ b: Double) -> Double {
        let (p, n) = cycle(t, duration: duration, delay: delay)
        let q = n.isMultiple(of: 2) ? p : 1 - p
        return a + (b - a) * easeInOut(q)
    }

    /// `sbBlink` with `steps(1)`: shown for the first 56 % of each period.
    static func blinkOn(_ t: Double, period: Double) -> Bool {
        cycle(t, duration: period, delay: 0).0 < 0.56
    }

    // MARK: per state

    /// A bar's vertical scale (about its own centre). `level` (0...1) is
    /// the real audio while listening or replying; nil: the identity's own
    /// rhythm.
    static func barScale(_ state: MarkState, bar i: Int, at t: Double, level: Double? = nil) -> Double {
        switch state {
        case .idle:
            return pingPong(t, duration: breathe, delay: breatheDelays[i], breatheRange.lowerBound, breatheRange.upperBound)
        case .listening:
            return follow(level, range: talkRange,
                          rhythm: alternate(t, duration: talkDurations[i], delay: talkDelays[i], 0, 1))
        case .replying:
            return follow(level, range: speakRange,
                          rhythm: alternate(t, duration: speakDurations[i], delay: speakDelays[i], 0, 1))
        case .working:
            return 1
        }
    }

    /// The scale for a bar whose rhythm (0...1) is shaped by a level: no
    /// level, the rhythm alone spans the range; silence, the bottom; a loud
    /// voice, the top, the rhythm still moving it a little.
    static func follow(_ level: Double?, range: ClosedRange<Double>, rhythm: Double) -> Double {
        let span = range.upperBound - range.lowerBound
        guard let level else { return range.lowerBound + span * rhythm }
        let l = min(1, max(0, level))
        let swing = (1 - followRhythm) + followRhythm * rhythm
        return range.lowerBound + span * l * swing
    }

    /// The chevron's lean to the right, in box units.
    static func chevronShift(_ state: MarkState, at t: Double) -> Double {
        state == .listening ? pingPong(t, duration: lean, 0, leanDistance) : 0
    }

    static func chevronOpacity(_ state: MarkState) -> Double {
        state == .working || state == .replying ? dimChevron : 1
    }

    static func cursorOn(_ state: MarkState, at t: Double) -> Bool {
        switch state {
        case .idle: blinkOn(t, period: idleBlink)
        case .working: blinkOn(t, period: workBlink)
        case .listening, .replying: true
        }
    }
}

/// Working: each bar is a short column of characters. A bright head drops
/// down each column (8 rows, 4 shown) every 80 ms with a column's own
/// chance, leaving a fading trail, while a quarter of the characters change.
@MainActor
final class MarkRain {
    static let characters = Array("#!$%&*?@+=0123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghkmnpqrstuvwxyzｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾅﾆﾇﾈﾉﾊﾋﾌﾍﾎﾏﾐﾑﾒﾓﾔﾕﾖﾗﾘﾙﾚﾛﾜ")
    static let tick: Double = 0.08
    static let rows = 8
    static let speeds: [Double] = [0.55, 0.8, 0.45]
    static let changeChance = 0.25
    /// The trail's opacity by distance from the head; further rows `rest`.
    static let fade: [Double] = [1, 0.9, 0.6, 0.35, 0.15]
    static let rest = 0.06

    private(set) var heads = [0, 3, 6]
    private(set) var grid: [[Character]]
    private var rng: SeededRandom
    private var lastTick: Int?

    init(seed: Int = Int.random(in: 0..<1_000_000)) {
        var rng = SeededRandom(seed)
        grid = (0..<3).map { _ in (0..<4).map { _ in Self.pick(&rng) } }
        self.rng = rng
    }

    private static func pick(_ rng: inout SeededRandom) -> Character {
        characters[Int(rng.next() % UInt64(characters.count))]
    }

    /// Steps to `t` (seconds), at most a few ticks at once.
    func advance(to t: Double) {
        let n = Int(floor(t / Self.tick))
        guard let last = lastTick else { lastTick = n; return }
        for _ in 0..<min(max(0, n - last), 4) { step() }
        lastTick = n
    }

    func step() {
        for i in heads.indices where rng.next(in: 0...1) < Self.speeds[i] {
            heads[i] = (heads[i] + 1) % Self.rows
        }
        for i in grid.indices {
            for j in grid[i].indices where j == heads[i] || rng.next(in: 0...1) < Self.changeChance {
                grid[i][j] = Self.pick(&rng)
            }
        }
    }

    /// A cell's opacity, and whether it is the bright head.
    func cell(column i: Int, row j: Int) -> (opacity: Double, head: Bool) {
        let d = (heads[i] - j + Self.rows) % Self.rows
        return (d < Self.fade.count ? Self.fade[d] : Self.rest, d == 0)
    }
}

/// The mark, drawn. `level` reads the live audio level (0...1) each frame
/// while listening or replying; nil, or returning nil, keeps the
/// identity's own rhythm. With Reduce Motion it holds still: the state
/// shows in colour (lime bars, characters, a dimmed chevron).
struct VoicePromptMark: View {
    var state: MarkState = .idle
    var palette: MarkPalette = .brand
    var level: (@MainActor (Date) -> Double?)? = nil
    /// false: drawn once, at rest (the idle mark without its blink).
    var animated = true

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var shown: MarkState?
    @State private var previous: MarkState = .idle
    @State private var changedAt = Date.distantPast
    @State private var rain = MarkRain()

    /// 30 fps: the level is read as often as it is metered.
    static let frameInterval: Double = 1.0 / 30

    private var still: Bool { reduceMotion || !animated }

    var body: some View {
        TimelineView(.animation(minimumInterval: Self.frameInterval, paused: still)) { ctx in
            Canvas { g, size in
                draw(&g, size: size, now: ctx.date)
            }
        }
        .aspectRatio(1, contentMode: .fit)
        .onChange(of: state, initial: true) { old, new in
            guard shown != nil else { shown = new; previous = new; return }
            previous = old
            shown = new
            changedAt = Date()
        }
        .accessibilityHidden(true)
    }

    private func draw(_ g: inout GraphicsContext, size: CGSize, now: Date) {
        let s = shown ?? state
        let u = min(size.width, size.height) / MarkGeometry.box
        let origin = CGPoint(x: (size.width - u * MarkGeometry.box) / 2, y: (size.height - u * MarkGeometry.box) / 2)
        func p(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: origin.x + x * u, y: origin.y + y * u) }

        let t = still ? 0 : now.timeIntervalSinceReferenceDate
        // The .3 s cross-fade of colours and opacities from the last state.
        let blend = still ? 1 : MarkMotion.ease(min(1, max(0, now.timeIntervalSince(changedAt)) / MarkMotion.transition))
        func mix(_ a: Double, _ b: Double) -> Double { a + (b - a) * blend }
        let level = still ? nil : self.level?(now)

        // Chevron.
        let shift = still ? 0 : MarkMotion.chevronShift(s, at: t)
        var chev = Path()
        for (k, q) in MarkGeometry.chevron.enumerated() {
            let pt = p(q.x + shift, q.y)
            if k == 0 { chev.move(to: pt) } else { chev.addLine(to: pt) }
        }
        g.stroke(chev, with: .color(palette.accent.opacity(mix(MarkMotion.chevronOpacity(previous), MarkMotion.chevronOpacity(s)))),
                 style: StrokeStyle(lineWidth: MarkGeometry.chevronWidth * u, lineCap: .round, lineJoin: .round))

        // Bars.
        let barsOpacity = mix(previous == .working ? 0 : 1, s == .working ? 0 : 1)
        if barsOpacity > 0.001 {
            let from = previous == .listening ? palette.listening : palette.bars
            let to = s == .listening ? palette.listening : palette.bars
            let color = from == to ? to : from.mix(with: to, by: blend)
            for (i, r) in MarkGeometry.bars.enumerated() {
                let k = still ? 1 : CGFloat(MarkMotion.barScale(s, bar: i, at: t, level: level))
                let h = r.height * k
                let rect = CGRect(x: origin.x + r.minX * u, y: origin.y + (r.midY - h / 2) * u, width: r.width * u, height: h * u)
                let corner = CGSize(width: MarkGeometry.barRadius * u, height: MarkGeometry.barRadius * k * u)
                g.fill(Path(roundedRect: rect, cornerSize: corner), with: .color(color.opacity(barsOpacity)))
            }
        }

        // Working: the characters.
        let glyphs = mix(previous == .working ? 1 : 0, s == .working ? 1 : 0)
        if glyphs > 0.001 {
            if !still { rain.advance(to: t) }
            g.drawLayer { layer in
                layer.addFilter(.shadow(color: palette.accent.opacity(0.75), radius: 1.5 * u))
                for (i, x) in MarkGeometry.glyphColumns.enumerated() {
                    for (j, y) in MarkGeometry.glyphRows.enumerated() {
                        let c = rain.cell(column: i, row: j)
                        let text = Text(String(rain.grid[i][j]))
                            .font(.custom(BrandFont.mono, fixedSize: MarkGeometry.glyphSize * u))
                            .foregroundColor((c.head ? palette.head : palette.accent).opacity(c.opacity * glyphs))
                        layer.draw(layer.resolve(text), at: p(x, y), anchor: .center)
                    }
                }
            }
        }

        // Cursor.
        if still || MarkMotion.cursorOn(s, at: t) {
            let r = MarkGeometry.cursor
            g.fill(Path(roundedRect: CGRect(x: origin.x + r.minX * u, y: origin.y + r.minY * u,
                                            width: r.width * u, height: r.height * u),
                        cornerRadius: MarkGeometry.cursorRadius * u),
                   with: .color(palette.accent))
        }
    }
}

// MARK: - Type

/// The identity's faces, bundled (Sources/Fonts, OFL): JetBrains Mono for
/// the wordmark and mark labels, Inter for interface labels next to the
/// mark. The rest of the app keeps the system font.
enum BrandFont {
    static let mono = "JetBrainsMono-Bold"
    static let interface = "Inter-Medium"

    /// JetBrains Mono Bold, scaling with Dynamic Type from `size`.
    static func mono(_ size: CGFloat, relativeTo style: Font.TextStyle = .body) -> Font {
        .custom(mono, size: size, relativeTo: style)
    }

    static func interface(_ size: CGFloat, relativeTo style: Font.TextStyle = .body) -> Font {
        .custom(interface, size: size, relativeTo: style)
    }
}

/// "switchboard" in JetBrains Mono Bold, tracked -0.02 em.
struct Wordmark: View {
    var size: CGFloat = 18
    var color: Color = Theme.brandPaper

    var body: some View {
        Text("switchboard")
            .font(BrandFont.mono(size, relativeTo: .title3))
            .tracking(-0.02 * size)
            .foregroundStyle(color)
            .lineLimit(1)
    }
}

/// The mark and the wordmark side by side (the identity's primary lockup:
/// the mark 40 % taller than the text, 12 apart at 24 pt type).
struct MarkLockup: View {
    var size: CGFloat = 18
    var state: MarkState = .idle

    var body: some View {
        HStack(spacing: size * 0.5) {
            VoicePromptMark(state: state).frame(width: size * 1.6, height: size * 1.6)
            Wordmark(size: size)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Switchboard")
    }
}
