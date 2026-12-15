import AVFAudio
import Speech
import SwiftUI

// OWNER: agent "sidebar" (docs/duet-ui.md). The channel sidebar, the
// channel long-press menu, Instructions and Customize sheets, and the
// access sheet behind the logo. Sizes are read from the reference
// recording at 3x (pixels / 3 = points).

// MARK: - Local channel settings

/// How a channel looks here: its icon, colour and shown name. The icon and
/// colour are the server's (Channel.icon, .color); the shown name, and
/// what older versions kept before the server had them, are on this iPhone
/// (UserDefaults, by channel id).
struct SidebarLook: Codable, Equatable {
    var icon: String
    var color: String
    var name: String?
}

enum SidebarStore {
    /// The colour row of the Customize sheet, as measured.
    static let palette = ["E56E9A", "E8C3C6", "E7BFAB", "D58700", "4AB645",
                          "31B281", "BCCADA", "619BE9", "9589E7"]

    /// The icon grid of the Customize sheet. "check" is our own drawing.
    static let icons = [
        "check", "calendar", "envelope", "dollarsign.circle", "chart.bar", "globe", "mappin.circle", "house",
        "cube", "play.rectangle.on.rectangle", "folder", "pencil.line", "magnifyingglass", "heart", "person.2", "briefcase",
        "book", "airplane", "car", "fork.knife", "bag", "gift", "leaf", "music.note",
        "paintpalette", "bolt", "megaphone", "stethoscope", "scalemass", "video", "chevron.left.forwardslash.chevron.right",
    ]

    private static var defaults: UserDefaults { .standard }

    static func look(_ channel: Channel) -> SidebarLook {
        var look = localLook(channel.id) ?? defaultLook(channel)
        if let icon = channel.icon, !icon.isEmpty { look.icon = icon }
        if let color = channel.color, !color.isEmpty { look.color = color }
        return look
    }

    private static func localLook(_ id: String) -> SidebarLook? {
        guard let data = defaults.data(forKey: "sb.channel.look.\(id)") else { return nil }
        return try? JSONDecoder().decode(SidebarLook.self, from: data)
    }

    private static func defaultLook(_ channel: Channel) -> SidebarLook {
        let pinned = ["dednets": "E56E9A", "switchboard": "9589E7", "infra": "E5764A"]
        let color = pinned[channel.name]
            ?? palette[abs(channel.id.unicodeScalars.reduce(0) { $0 &* 31 &+ Int($1.value) }) % palette.count]
        return SidebarLook(icon: "check", color: color, name: nil)
    }

    static func setLook(_ look: SidebarLook, for id: String) {
        defaults.set(try? JSONEncoder().encode(look), forKey: "sb.channel.look.\(id)")
    }

    static func instructions(_ id: String) -> String? {
        defaults.string(forKey: "sb.channel.instructions.\(id)")
    }

    static func setInstructions(_ text: String, for id: String) {
        defaults.set(text, forKey: "sb.channel.instructions.\(id)")
    }

    /// The server's instructions, else what this iPhone kept before.
    static func instructions(_ channel: Channel) -> String? {
        if let s = channel.instructions, !s.isEmpty { return s }
        return instructions(channel.id)
    }

    /// What to upload once, for a channel the server knows no instructions,
    /// icon or colour of, from what this iPhone kept: nil, nothing to send.
    static func migration(_ channel: Channel) -> (instructions: String?, icon: String?, color: String?)? {
        guard !defaults.bool(forKey: "sb.channel.migrated.\(channel.id)") else { return nil }
        var out: (instructions: String?, icon: String?, color: String?) = (nil, nil, nil)
        if channel.instructions?.isEmpty ?? true, let s = instructions(channel.id), !s.isEmpty {
            out.instructions = s
        }
        if channel.icon?.isEmpty ?? true, channel.color?.isEmpty ?? true, let l = localLook(channel.id) {
            out.icon = l.icon
            out.color = l.color
        }
        return out.instructions == nil && out.icon == nil ? nil : out
    }

    static func markMigrated(_ id: String) {
        defaults.set(true, forKey: "sb.channel.migrated.\(id)")
    }

    static func title(_ channel: Channel) -> String {
        let name = look(channel).name ?? ""
        return name.isEmpty ? channel.name : name
    }

    static func subtitle(_ channel: Channel) -> String {
        for s in [instructions(channel), channel.topic, channel.summary] {
            if let s, !s.isEmpty { return s.components(separatedBy: .newlines).first ?? s }
        }
        return channel.folder
    }
}

extension Color {
    init(sidebarHex hex: String) {
        let v = UInt64(hex, radix: 16) ?? 0
        self.init(red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}

private enum SB {
    static let panelWidth: CGFloat = 335
    static let highlight = Color(white: 52 / 255)
    static let sheet = Color(white: 21 / 255)
    static let sheetField = Color(white: 29 / 255)
    static let capsule = Color(white: 41 / 255)
    static let line = Color.white.opacity(0.16)
    static let destructive = Color(red: 1, green: 0.27, blue: 0.23)
    /// Subtitles and captions: lighter than Theme.secondary, as measured.
    static let soft = Color(red: 193 / 255, green: 193 / 255, blue: 186 / 255)
}

// MARK: - Glyphs

/// A box with a tick that runs out past its top right corner.
private struct SidebarCheckBox: View {
    let color: Color
    let size: CGFloat

    var body: some View {
        let w = size * 0.075
        ZStack(alignment: .topLeading) {
            RoundedRectangle(cornerRadius: size * 0.08)
                .fill(color.opacity(0.3))
                .overlay(RoundedRectangle(cornerRadius: size * 0.08).stroke(color, lineWidth: w))
                .frame(width: size * 0.8, height: size * 0.72)
                .offset(x: size * 0.02, y: size * 0.16)
            Path { p in
                p.move(to: CGPoint(x: size * 0.22, y: size * 0.5))
                p.addLine(to: CGPoint(x: size * 0.4, y: size * 0.66))
                p.addLine(to: CGPoint(x: size * 0.98, y: size * 0.26))
            }
            .stroke(color, style: StrokeStyle(lineWidth: w, lineCap: .round, lineJoin: .round))
        }
        .frame(width: size, height: size, alignment: .topLeading)
    }
}

/// A channel's icon in its colour.
struct SidebarGlyph: View {
    let icon: String
    let color: Color
    var size: CGFloat = 22

    var body: some View {
        if icon == "check" {
            SidebarCheckBox(color: color, size: size)
        } else {
            Image(systemName: icon)
                .font(.system(size: size * 0.82, weight: .regular))
                .foregroundStyle(color)
                .frame(width: size, height: size)
        }
    }
}

/// The "└" that hangs a channel under Everything.
private struct SidebarBranch: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        let radius: CGFloat = 6
        p.move(to: CGPoint(x: r.minX, y: r.minY))
        p.addLine(to: CGPoint(x: r.minX, y: r.maxY - radius))
        p.addQuadCurve(to: CGPoint(x: r.minX + radius, y: r.maxY), control: CGPoint(x: r.minX, y: r.maxY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.maxY))
        return p
    }
}

// MARK: - The sidebar

struct SidebarView: View {
    let api: API
    @Binding var selected: Channel?
    /// The shell opened it: the rows fade in, staggered (§6.1).
    var open = true
    let close: () -> Void

    @State private var channels: [Channel] = []
    @State private var shown = false
    /// The rows are drawn: from opening until the card has slid back over
    /// them. Closed, they're gone (not just transparent), so VoiceOver and
    /// the UI tests don't find a sidebar that isn't there.
    @State private var drawn = false
    /// Counts openings: a close that finished late doesn't undraw a reopened panel.
    @State private var openings = 0
    @State private var revision = 0
    @State private var instructionsFor: Channel?
    @State private var customizeFor: Channel?
    @State private var deleting: Channel?
    @State private var creating = false
    @State private var failure: String?
    @Namespace private var ns

    private var samples: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["SB_SAMPLE_CHANNELS"] == "1"
        #else
        false
        #endif
    }

    /// The panel: x 0–334, under the app card (navigation.md §3.3). The
    /// shell draws the card, its dim and the drag that closes it.
    var body: some View {
        ZStack(alignment: .topLeading) {
            if drawn { panel }
        }
            .frame(width: SB.panelWidth, alignment: .leading)
            .frame(maxHeight: .infinity, alignment: .top)
            .background(Theme.bg.ignoresSafeArea())
            .task { await load() }
            .onReceive(NotificationCenter.default.publisher(for: .channelSessionChanged)) { notification in
                guard let updated = notification.object as? Channel,
                      let index = channels.firstIndex(where: { $0.id == updated.id }) else { return }
                channels[index] = updated
            }
            .onAppear { if open { drawn = true; reveal() } }
            .onChange(of: open) { _, now in
                if now {
                    openings += 1
                    drawn = true
                    reveal()
                    Task { await load() }
                } else {
                    // The rows leave with the panel; they fade in again next time.
                    var t = Transaction()
                    t.disablesAnimations = true
                    withTransaction(t) { shown = false }
                    let opening = openings
                    Task {
                        try? await Task.sleep(for: .seconds(Motion.panel.duration))
                        if openings == opening { drawn = false }
                    }
                }
            }
            .sheet(item: $instructionsFor) { c in
                SidebarInstructionsSheet(channel: c, api: api) { reload() }
            }
            .sheet(item: $customizeFor) { c in
                SidebarCustomizeSheet(channel: c, api: api) { reload() }
            }
            .sheet(isPresented: $creating) {
                NewChannelSheet(api: api, taken: channels.map(\.name), sample: samples) { c in
                    Task { await opened(c) }
                }
            }
            .alert("Delete #\(deleting?.name ?? "")?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                   presenting: deleting) { c in
                Button("Delete", role: .destructive) { Task { await op(c, "delete") } }
                Button("Cancel", role: .cancel) {}
            } message: { _ in
                Text("The channel and its history go away. This can't be undone.")
            }
            .alert("Couldn't do that", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
                Button("OK", role: .cancel) {}
            } message: { Text(failure ?? "") }
    }

    private func reveal() {
        withAnimation(Motion.instant) { shown = false }
        DispatchQueue.main.async { shown = true }
    }

    /// Each row fades in over `motion.fade`, ≈33 ms after the one above;
    /// no per-row slide (the panel slides as a whole). Measured: header at
    /// 33 ms, Everything at 167 ms, then one row per 33 ms (§6.1).
    private func entrance(_ step: Int) -> Animation {
        Motion.fade.delay(step == 0 ? 0.033 : 0.167 + 0.033 * Double(step - 1))
    }

    private var panel: some View {
        VStack(alignment: .leading, spacing: 0) {
            // The lockup: the mark and "switchboard" from x 26.7, y 96–121.
            MarkLockup(size: 19)
                .padding(.leading, 24)
                .frame(height: 30)
                .padding(.top, 31.5)
                .opacity(shown ? 1 : 0)
                .animation(entrance(0), value: shown)
            // The header rule at y 138, x 20–314.
            Rectangle().fill(Theme.separatorStrong).frame(height: Theme.separatorStrongWidth)
                .padding(.leading, 20).padding(.trailing, SB.panelWidth - 314)
                .padding(.top, 17)
                .opacity(shown ? 1 : 0)
                .animation(entrance(0), value: shown)

            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    everythingRow
                        .padding(.top, 13)
                        .padding(.bottom, 2)
                        .opacity(shown ? 1 : 0)
                        .animation(entrance(1), value: shown)
                    ForEach(Array(visible.enumerated()), id: \.element.id) { i, c in
                        channelRow(c)
                            .opacity(shown ? 1 : 0)
                            .animation(entrance(2 + i), value: shown)
                    }
                    newChannelRow
                        .opacity(shown ? 1 : 0)
                        .animation(entrance(2 + visible.count), value: shown)
                }
            }
            .scrollBounceBehavior(.basedOnSize)
            // Offers: a glass button where the tab bar's left end was (x 16–64, y 788–836).
            Button {} label: {
                SidebarTicket()
                    .stroke(Theme.iconPrimary, style: StrokeStyle(lineWidth: 1.6, lineJoin: .round))
                    .frame(width: 21, height: 16)
                    .overlay(
                        Path { p in p.move(to: CGPoint(x: 8, y: 4)); p.addLine(to: CGPoint(x: 8, y: 12)) }
                            .stroke(Theme.iconPrimary, style: StrokeStyle(lineWidth: 1.6, lineCap: .round, dash: [2, 2.5]))
                            .frame(width: 21, height: 16)
                    )
                    .frame(width: Theme.sizeTopBarButton, height: Theme.sizeTopBarButton)
                    .chromeGlass(Circle())
            }
            .buttonStyle(ChromePress())
            .accessibilityLabel("Offers")
            .padding(.leading, Theme.marginScreen)
            .padding(.bottom, 4)
        }
        .id(revision)
    }

    private var visible: [Channel] { channels.filter { !$0.isArchived } }

    /// The selected row's 52 pt `rowPressed` capsule, `radiusCard`; it
    /// moves to the tapped row before the panel leaves (§6.2).
    private func highlight(_ on: Bool) -> some View {
        ZStack {
            if on {
                RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous)
                    .fill(LinearGradient(colors: [Theme.rowPressed, Color(hex: 0x2F2F2F)],
                                         startPoint: .leading, endPoint: .trailing))
                    .matchedGeometryEffect(id: "sidebarSelection", in: ns)
            }
        }
    }

    private var everythingRow: some View {
        Button {
            withAnimation(Motion.panel.animation) { selected = nil }
            close()
        } label: {
            HStack(spacing: 0) {
                // Icon x 31–53; title x 65.
                Image(systemName: "square.stack.3d.up")
                    .font(.system(size: 21, weight: .regular))
                    .foregroundStyle(Theme.accent)
                    .frame(width: 22)
                    .padding(.leading, 15)
                VStack(alignment: .leading, spacing: 1) {
                    Text("Everything")
                        .typeStyle(Typography.rowTitleLarge)
                        .foregroundStyle(Theme.textPrimary)
                    Text("Your main channel")
                        .typeStyle(Typography.caption2)
                        .foregroundStyle(Theme.textSecondary)
                }
                .padding(.leading, 12)
                Spacer(minLength: 0)
            }
            .frame(height: 52)
            .background(highlight(selected == nil))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, Theme.marginScreen)
        .padding(.trailing, SB.panelWidth - 317 - Theme.marginScreen)
        .accessibilityIdentifier("sidebar-everything")
    }

    private func channelRow(_ c: Channel) -> some View {
        let look = SidebarStore.look(c)
        let isOn = selected?.id == c.id
        return Button {
            withAnimation(Motion.panel.animation) { selected = c }
            close()
        } label: {
            HStack(spacing: 0) {
                SidebarBranch()
                    .stroke(Theme.separatorStrong, lineWidth: 1.2)
                    .frame(width: 16, height: 17)
                    .offset(y: -8.5)
                    .padding(.leading, 23)
                HStack(spacing: 0) {
                    // Icon x 64–85; title x 97.7.
                    SidebarGlyph(icon: look.icon, color: Color(sidebarHex: look.color), size: 21)
                        .frame(width: 33.7, alignment: .trailing)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(SidebarStore.title(c))
                            .typeStyle(Typography.rowTitleLarge)
                            .foregroundStyle(Theme.textPrimary)
                        HarnessCaption(channel: c)
                    }
                    .padding(.leading, 12)
                    .padding(.trailing, 12)
                    Spacer(minLength: 0)
                }
                .frame(minHeight: 52)
                .background(highlight(isOn))
            }
            .padding(.vertical, 2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, Theme.marginScreen)
        .padding(.trailing, SB.panelWidth - 317 - Theme.marginScreen)
        .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
        .tint(Theme.textPrimary)
        .contextMenu {
            Button { instructionsFor = c } label: { Label { Text("Instructions") } icon: { Image(uiImage: SidebarMenuIcons.note) } }
            Button { customizeFor = c } label: { Label { Text("Customize #\(c.name)") } icon: { Image(uiImage: SidebarMenuIcons.symbol("paintpalette")) } }
            Button { Task { await op(c, "archive") } } label: { Label { Text("Archive") } icon: { Image(uiImage: SidebarMenuIcons.symbol("archivebox")) } }
            Divider()
            Button(role: .destructive) { deleting = c } label: { Label { Text("Delete") } icon: { Image(uiImage: SidebarMenuIcons.symbol("trash", UIColor(Theme.destructive))) } }
            Divider()
            Button {} label: { Label { Text("Ask Siri") } icon: { Image(uiImage: SidebarMenuIcons.assistant) } }
        }
        .accessibilityIdentifier("sidebar-channel-\(c.name)")
    }

    private var newChannelRow: some View {
        Button { creating = true } label: {
            HStack(spacing: 0) {
                Image(systemName: "plus")
                    .font(.system(size: 21, weight: .light))
                    .foregroundStyle(Theme.text)
                    .frame(width: 40)
                    .padding(.leading, 39)
                Text("New channel")
                    .font(.system(size: 18.5, weight: .medium))
                    .foregroundStyle(Theme.text)
                Spacer(minLength: 0)
            }
            .frame(height: 56)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 16)
        .accessibilityIdentifier("sidebar-new-channel")
    }

    /// After the New channel sheet made one: the list again, the new
    /// channel chosen, and the sidebar closed once the sheet has gone.
    private func opened(_ made: CreatedChannel) async {
        if samples {
            let c = Self.sample(made.name, "")
            if !channels.contains(where: { $0.id == c.id }) { channels.append(c) }
            try? await Task.sleep(for: .milliseconds(350))
            withAnimation(.snappy(duration: 0.25)) { selected = c }
            close()
            return
        }
        if let list = try? await api.channels() { withAnimation(.snappy) { channels = list } }
        try? await Task.sleep(for: .milliseconds(350))
        guard let c = channels.first(where: { $0.id == made.id }) else { return }
        withAnimation(.snappy(duration: 0.25)) { selected = c }
        close()
    }

    private func load() async {
        if samples {
            if !Self.samplesReset {
                // Each launch starts from the recording's state.
                Self.samplesReset = true
                for c in Self.sampleChannels {
                    UserDefaults.standard.removeObject(forKey: "sb.channel.look.\(c.id)")
                    UserDefaults.standard.removeObject(forKey: "sb.channel.instructions.\(c.id)")
                }
            }
            if channels.isEmpty { channels = Self.sampleChannels }
            return
        }
        guard var list = try? await api.channels() else { return }
        channels = list
        // Once: what older versions kept only on this iPhone goes to the server.
        var sent = false
        for c in list where !c.id.hasPrefix("sample-") {
            guard let m = SidebarStore.migration(c) else { continue }
            if (try? await api.updateChannel(c.id, instructions: m.instructions, icon: m.icon, color: m.color)) != nil {
                SidebarStore.markMigrated(c.id)
                sent = true
            }
        }
        if sent, let fresh = try? await api.channels() { list = fresh; channels = list }
    }

    /// After a sheet saved: the channels again, with what it changed.
    private func reload() {
        revision += 1
        Task { await load() }
    }

    /// archive or delete: owner only, the server checks.
    private func op(_ c: Channel, _ name: String) async {
        if samples {
            withAnimation(.snappy) { channels.removeAll { $0.id == c.id } }
        } else {
            do {
                // The server deletes only an archived channel: archive first.
                if name == "delete" && !c.isArchived && !c.isPending {
                    _ = try await api.channelOp(c.id, "archive")
                }
                _ = try await api.channelOp(c.id, name)
            } catch {
                failure = error.localizedDescription
                return
            }
            if let list = try? await api.channels() { withAnimation(.snappy) { channels = list } }
        }
        if selected?.id == c.id { selected = nil }
    }

    @MainActor private static var samplesReset = false

    static let sampleChannels: [Channel] = [
        sample("dednets", "You work on the DedNets project"),
        sample("switchboard", "Planning and building Switchboard, a voice-first way to run coding agents"),
        sample("infra", "Keeping Luiz's self-hosted infrastructure healthy and up to date"),
    ]

    private static func sample(_ name: String, _ topic: String) -> Channel {
        Channel(id: "sample-\(name)", name: name, topic: topic, repo: "/srv/\(name)", dir: "/srv/\(name)",
                branch: nil, agent: "opencode", pending: nil, archived: nil, status: "idle", summary: nil,
                queued: 0, running: nil, session: nil)
    }
}

// MARK: - Sheet chrome

/// Cancel / title / Save, as capsules, like the recording's sheets.
private struct SidebarSheetHeader: View {
    let title: String
    let canSave: Bool
    let cancel: () -> Void
    let save: () -> Void

    var body: some View {
        ZStack {
            Text(title)
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(Theme.text)
                .lineLimit(1)
                .padding(.horizontal, 96)
            HStack {
                capsule("Cancel", on: true, action: cancel)
                Spacer()
                capsule("Save", on: canSave, action: save)
            }
        }
        .padding(.horizontal, 16)
        .frame(height: 43)
    }

    private func capsule(_ label: String, on: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(.system(size: 17))
                .foregroundStyle(on ? Theme.text : Theme.text.opacity(0.35))
                .padding(.horizontal, 17)
                .frame(height: 43)
                .background(Capsule().fill(SB.capsule))
                .overlay(Capsule().stroke(Color.white.opacity(0.07), lineWidth: 1))
        }
        .buttonStyle(.plain)
        .allowsHitTesting(on)
    }
}

// MARK: - Instructions

private struct SidebarInstructionsSheet: View {
    let channel: Channel
    let api: API
    let saved: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var original = ""
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SidebarSheetHeader(title: "Instructions", canSave: text != original,
                               cancel: { dismiss() },
                               save: { Task { await save() } })
                .padding(.top, 16)
            Text("#\(channel.name)")
                .font(.system(size: 17))
                .foregroundStyle(Theme.secondary)
                .padding(.leading, 32)
                .padding(.top, 27)
            ZStack(alignment: .topLeading) {
                RoundedRectangle(cornerRadius: 24, style: .continuous).fill(SB.sheetField)
                TextEditor(text: $text)
                    .font(.system(size: 16))
                    .foregroundStyle(Theme.text)
                    .scrollContentBackground(.hidden)
                    .focused($focused)
                    .padding(.horizontal, 11)
                    .padding(.top, 0)
                    .accessibilityIdentifier("instructionsText")
            }
            .frame(height: 183)
            .padding(.horizontal, 17)
            .padding(.top, 8)
            Text("Switchboard follows these instructions in this channel and its tasks.")
                .font(.system(size: 14))
                .foregroundStyle(SB.soft)
                .padding(.horizontal, 32)
                .padding(.top, 10)
            Spacer()
        }
        .presentationDetents([.large])
        .presentationBackground(SB.sheet)
        .presentationCornerRadius(40)
        .onAppear {
            original = SidebarStore.instructions(channel) ?? channel.topic ?? ""
            text = original
            focused = true
        }
    }

    /// On the server (the sample channels: on this iPhone). If the server
    /// can't be reached the sheet stays open, Save still lit.
    private func save() async {
        if channel.id.hasPrefix("sample-") {
            SidebarStore.setInstructions(text, for: channel.id)
        } else {
            guard (try? await api.updateChannel(channel.id, instructions: text)) != nil else { return }
            SidebarStore.markMigrated(channel.id)
        }
        saved()
        dismiss()
    }
}

// MARK: - Customize

private struct SidebarCustomizeSheet: View {
    let channel: Channel
    let api: API
    let saved: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var look = SidebarLook(icon: "check", color: SidebarStore.palette[0])
    @State private var original = SidebarLook(icon: "check", color: SidebarStore.palette[0])
    @State private var name = ""

    var body: some View {
        let color = Color(sidebarHex: look.color)
        VStack(spacing: 0) {
            SidebarSheetHeader(title: "Customize #\(channel.name)", canSave: changed,
                               cancel: { dismiss() },
                               save: { Task { await save() } })
                .padding(.top, 14)
            SidebarGlyph(icon: look.icon, color: color, size: 74)
                .frame(height: 74)
                .padding(.top, 37)
                .animation(.snappy, value: look)
            TextField("Name", text: $name)
                .font(.system(size: 19.5))
                .foregroundStyle(Theme.text)
                .padding(.horizontal, 16)
                .frame(height: 51)
                .background(Capsule().fill(SB.sheetField))
                .padding(.horizontal, 16)
                .padding(.top, 59)
                .accessibilityIdentifier("customizeName")
            iconGrid(color)
                .padding(.top, 13)
            HStack(spacing: 0) {
                ForEach(SidebarStore.palette, id: \.self) { hex in
                    Button { withAnimation(.snappy) { look.color = hex } } label: {
                        ZStack {
                            Circle().fill(Color(sidebarHex: hex)).frame(width: 28, height: 28)
                            if hex == look.color {
                                Circle().stroke(Color.white, lineWidth: 2).frame(width: 33.5, height: 33.5)
                            }
                        }
                        .frame(width: 40, height: 40)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Colour \(hex)")
                }
            }
            .padding(.top, 20)
            Spacer(minLength: 0)
        }
        .presentationDetents([.height(536)])
        .presentationBackground(SB.sheet)
        .presentationCornerRadius(48)
        .onAppear {
            look = SidebarStore.look(channel)
            original = look
            name = SidebarStore.title(channel)
        }
    }

    /// The icon and colour on the server, the shown name on this iPhone.
    /// If the server can't be reached the sheet stays open.
    private func save() async {
        if !channel.id.hasPrefix("sample-"), look.icon != original.icon || look.color != original.color {
            guard (try? await api.updateChannel(channel.id, icon: look.icon, color: look.color)) != nil else { return }
            SidebarStore.markMigrated(channel.id)
        }
        var l = look
        l.name = name == channel.name ? nil : name
        SidebarStore.setLook(l, for: channel.id)
        saved()
        dismiss()
    }

    private var changed: Bool {
        look.icon != original.icon || look.color != original.color || name != SidebarStore.title(channel)
    }

    private func iconGrid(_ color: Color) -> some View {
        let rows = stride(from: 0, to: SidebarStore.icons.count, by: 8).map {
            Array(SidebarStore.icons[$0..<min($0 + 8, SidebarStore.icons.count)])
        }
        return VStack(spacing: 0) {
            ForEach(rows, id: \.self) { row in
                HStack(spacing: 0) {
                    ForEach(row, id: \.self) { icon in
                        Button { withAnimation(.snappy) { look.icon = icon } } label: {
                            SidebarGlyph(icon: icon, color: color, size: 26)
                                .frame(width: 42, height: 42)
                                .overlay {
                                    if icon == look.icon {
                                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                                            .stroke(Color.white, lineWidth: 2.5)
                                    }
                                }
                                .frame(width: 46, height: 45.5)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(icon)
                    }
                }
            }
        }
    }
}

// MARK: - Access

struct AccessSheet: View {
    let api: API
    let pairing: Pairing
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase

    @AppStorage(MicrophoneChoice.key) private var microphone = MicrophoneChoice.automatic
    @AppStorage(HostRecognition.settingKey) private var hostRecognition = false
    @AppStorage(VoiceMode.hostSpeechSettingKey) private var hostSpeech = false
    @State private var reach = AccessReach.load()
    @State private var channels: [Channel] = []
    @State private var agents: [String] = []
    /// nil: still asking the server.
    @State private var online: Bool?
    @State private var showFolders = false
    @State private var showProjectPermissions = false
    @State private var showMainMemory = false
    @State private var showBugReports = false
    @State private var creating = false
    // Machines (sessions.md §6d): nil until the server answers.
    @State private var machines: [Machine]?
    @State private var machinesFailure: String?
    @State private var machinesOpen: MachinesOpen?
    @Namespace private var machinesZoom
    @State private var mcpOpen = false
    @Namespace private var mcpZoom

    private var samples: Bool {
        #if DEBUG
        ProcessInfo.processInfo.environment["SB_SAMPLE_CHANNELS"] == "1"
        #else
        false
        #endif
    }

    /// What Switchboard really reaches (navigation.md §3.7, decided): the
    /// paired server, the channels' folders, the coding agents, and the
    /// iPhone permissions voice needs. Permissions not granted yet are
    /// "Suggested", with an Allow pill.
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                header
                Text("What Switchboard has access to")
                    .typeStyle(Typography.sectionLabel)
                    .foregroundStyle(Theme.textSecondary)
                    .padding(.leading, Theme.marginScreen + Theme.groupPadH)
                    .padding(.top, 28)
                card {
                    row("Your server", detail: serverDetail, systemImage: "server.rack")
                    separator
                    Toggle(isOn: $hostSpeech) {
                        row("Use host voice for calls", detail: "Your host reads replies aloud on the next call.",
                            systemImage: "waveform")
                    }
                    .padding(.trailing, Theme.groupPadH)
                    .accessibilityIdentifier("callHostSpeech")
                    separator
                    Menu {
                        MicrophoneOptions()
                    } label: {
                        row("Microphone", detail: microphone.display, systemImage: "mic",
                            chevron: "chevron.up.chevron.down")
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("microphoneInput")
                    separator
                    Toggle(isOn: $hostRecognition) {
                        row("Use host recognition", detail: "Send call and dictation audio to your host.",
                            systemImage: "text.bubble")
                    }
                    .padding(.trailing, Theme.groupPadH)
                    .accessibilityIdentifier("hostRecognition")
                    separator
                    Button { withAnimation(Motion.list.animation) { showFolders.toggle() } } label: {
                        row("Folders", detail: foldersDetail, systemImage: "folder",
                            chevron: showFolders ? "chevron.down" : "chevron.right",
                            add: { creating = true })
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("access-folders")
                    if showFolders {
                        ForEach(folders, id: \.self) { f in
                            Text(f)
                                .typeStyle(Typography.subhead)
                                .foregroundStyle(Theme.textSecondary)
                                .lineLimit(1)
                                .truncationMode(.middle)
                                .padding(.leading, Theme.groupPadH + 24)
                                .padding(.trailing, Theme.groupPadH)
                                .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
                                .transition(.opacity)
                        }
                    }
                    separator
                    row("Coding agents", detail: agentsDetail, systemImage: "chevron.left.forwardslash.chevron.right")
                    separator
                    Button { machinesOpen = MachinesOpen(adding: false) } label: {
                        row("Machines", detail: MachineText.accessDetail(machines, failure: machinesFailure),
                            systemImage: "desktopcomputer", chevron: "chevron.right",
                            add: machinesFailure == nil ? { machinesOpen = MachinesOpen(adding: true) } : nil,
                            addLabel: "Add a machine")
                    }
                    .buttonStyle(.plain)
                    .matchedTransitionSource(id: "machines", in: machinesZoom)
                    .accessibilityIdentifier("access-machines")
                    separator
                    Button { mcpOpen = true } label: {
                        row("MCP servers", detail: "Connections, channel access, and tool approvals",
                            systemImage: "point.3.connected.trianglepath.dotted", chevron: "chevron.right")
                    }
                    .buttonStyle(.plain)
                    .matchedTransitionSource(id: "mcp", in: mcpZoom)
                    .accessibilityIdentifier("access-mcp-servers")
                    separator
                    Button { showProjectPermissions = true } label: {
                        row("Project permissions", detail: "Standing rules for worker actions",
                            systemImage: "lock.shield", chevron: "chevron.right")
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("access-project-permissions")
                    separator
                    Button { showMainMemory = true } label: {
                        row("Main memory", detail: "Review saved preferences",
                            systemImage: "text.bubble", chevron: "chevron.right")
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("access-main-memory")
                    ForEach(granted, id: \.self) { k in
                        separator
                        row(k.title, detail: k.grantedDetail, systemImage: k.systemImage)
                    }
                }
                .padding(.top, 12)
                if !suggested.isEmpty {
                    Text("Suggested")
                        .typeStyle(Typography.sectionLabel)
                        .foregroundStyle(Theme.textSecondary)
                        .padding(.leading, Theme.marginScreen + Theme.groupPadH)
                        .padding(.top, 33)
                    card {
                        ForEach(Array(suggested.enumerated()), id: \.element) { i, k in
                            if i > 0 { separator }
                            suggestion(k)
                        }
                    }
                    .padding(.top, 12)
                }
                card {
                    Button { showBugReports = true } label: {
                        row("Bug reports", detail: "Private diagnostics from recent conversations",
                            systemImage: "ladybug", chevron: "chevron.right")
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("access-bug-reports")
                }
                .padding(.top, 20)
                UpdateCard(api: api) // the server's version and self-update (UpdateCard.swift)
                ProfileAccessRow(api: api) // name and "call me" (ProfileScreen.swift)
                // Which build this is (make ios-install stamps the time, UTC).
                Text("Build \(Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "?")")
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
                    .frame(maxWidth: .infinity)
                    .padding(.top, 20)
                    .accessibilityIdentifier("buildNumber")
                Color.clear.frame(height: 30)
            }
        }
        .scrollIndicators(.hidden)
        .background(Theme.bg.ignoresSafeArea())
        .presentationBackground(Theme.bg)
        .task { await load() }
        // Back from Settings: what was allowed there shows.
        .onChange(of: scenePhase) { _, p in if p == .active { reach = AccessReach.load() } }
        .fullScreenCover(item: $machinesOpen, onDismiss: { Task { await loadMachines() } }) { o in
            MachinesPage(api: api, pairing: pairing, startAdding: o.adding)
                .navigationTransition(.zoom(sourceID: "machines", in: machinesZoom))
        }
        .fullScreenCover(isPresented: $mcpOpen) {
            MCPServersPage(api: api, channels: channels)
                .navigationTransition(.zoom(sourceID: "mcp", in: mcpZoom))
        }
        .sheet(isPresented: $showProjectPermissions) {
            ProjectPermissionsSheet(api: api)
        }
        .sheet(isPresented: $showBugReports) {
            BugReportsPage(api: api)
        }
        .sheet(isPresented: $showMainMemory) {
            MainMemorySheet(api: api)
        }
        .sheet(isPresented: $creating) {
            NewChannelSheet(api: api, taken: channels.map(\.name), sample: samples) { _ in
                Task { await load() }
            }
        }
    }

    // MARK: header

    /// ‹ (`sizeSheetButton` glass at x 17.7, y 71) and the big logo
    /// (`sizeBigLogo` glass, centre (201, 122)), then the name in `title`.
    private var header: some View {
        ZStack(alignment: .topLeading) {
            VStack(spacing: 0) {
                // The stacked lockup (the identity's splash and about).
                SwitchboardLogo(size: 60)
                    .frame(width: Theme.sizeBigLogo, height: Theme.sizeBigLogo)
                    .chromeGlass(Circle(), interactive: false)
                Wordmark(size: 20)
                    .padding(.top, 14)
                    .accessibilityLabel("Switchboard")
            }
            .frame(maxWidth: .infinity)
            .padding(.top, 13)
            Button { dismiss() } label: {
                Image(systemName: "chevron.left")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Theme.iconPrimary)
                    .frame(width: Theme.sizeSheetButton, height: Theme.sizeSheetButton)
                    .chromeGlass(Circle())
            }
            .buttonStyle(ChromePress())
            .accessibilityLabel("Back")
            .padding(.leading, 17.7)
            .padding(.top, 9)
        }
    }

    // MARK: rows

    /// A 72.7 pt row: a neutral glyph, the label in `body`, what it reaches
    /// in `subhead`, the dashed "+" (when something can be added) and the chevron.
    private func row(_ title: String, detail: String, systemImage: String, chevron: String? = nil,
                     add: (() -> Void)? = nil, addLabel: String = "Add a folder") -> some View {
        HStack(spacing: 0) {
            Image(systemName: systemImage)
                .font(.system(size: Theme.glyphRow + 2))
                .foregroundStyle(Theme.iconSecondary)
                .frame(width: 24)
            VStack(alignment: .leading, spacing: 3) {
                Text(title).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                Text(detail)
                    .typeStyle(Typography.subhead)
                    .foregroundStyle(Theme.textSecondary)
                    .lineLimit(2)
            }
            .padding(.leading, 12)
            Spacer(minLength: 8)
            if let add {
                Button(action: add) {
                    Image(systemName: "plus")
                        .font(.system(size: 13, weight: .light))
                        .foregroundStyle(Theme.textSecondary)
                        .frame(width: 40, height: 40)
                        .overlay(Circle().stroke(Theme.dashedRing, style: StrokeStyle(lineWidth: 1, dash: Theme.dashedRingDash)))
                }
                .buttonStyle(Pressable())
                .accessibilityLabel(addLabel)
            }
            if let chevron {
                Image(systemName: chevron)
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 21, alignment: .trailing)
            }
        }
        .padding(.horizontal, Theme.groupPadH)
        .frame(minHeight: 72)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    /// A permission to grant: a neutral tile, its name, and an outline
    /// "Allow" pill (Settings when it was refused).
    private func suggestion(_ k: AccessReach.Kind) -> some View {
        HStack(spacing: 0) {
            RoundedRectangle(cornerRadius: Theme.radiusTile + 1, style: .continuous)
                .fill(Theme.bg)
                .frame(width: 40, height: 40)
                .overlay(Image(systemName: k.systemImage).font(.system(size: 18)).foregroundStyle(Theme.iconPrimary))
            VStack(alignment: .leading, spacing: 2) {
                Text(k.title).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary)
                Text(k.why).typeStyle(Typography.subhead).foregroundStyle(Theme.textSecondary)
            }
            .padding(.leading, 13)
            Spacer(minLength: 8)
            Button {
                Task { await allow(k) }
            } label: {
                Text(reach.denied(k) ? "Settings" : "Allow")
                    .typeStyle(Typography.bodyStrong)
                    .foregroundStyle(Theme.textPrimary)
                    .padding(.horizontal, 18)
                    .frame(height: 30.3)
                    .background(Capsule().fill(Theme.cardGrouped))
                    .overlay(Capsule().strokeBorder(Theme.chipStroke, lineWidth: 1))
            }
            .buttonStyle(Pressable())
            .accessibilityIdentifier("access-allow-\(k.rawValue)")
        }
        .padding(.horizontal, 15.3)
        .frame(height: 64.7)
    }

    private var separator: some View {
        Rectangle().fill(Theme.separator).frame(height: Theme.separatorPixels / 3)
            .padding(.horizontal, Theme.groupPadH)
    }

    private func card<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(spacing: 0, content: content)
            .background(RoundedRectangle(cornerRadius: Theme.radiusGroup, style: .continuous).fill(Theme.cardGrouped))
            .padding(.horizontal, Theme.marginScreen)
    }

    // MARK: what it reaches

    private var serverDetail: String {
        let host = URL(string: pairing.url)?.host ?? pairing.url
        switch online {
        case true?: return "\(host) · Connected"
        case false?: return "\(host) · Can't reach it right now"
        case nil: return host
        }
    }

    private var folders: [String] {
        var seen = Set<String>()
        return channels.filter { !$0.isArchived }.map(\.repo).filter { seen.insert($0).inserted }
    }

    private var foldersDetail: String {
        switch folders.count {
        case 0: "None yet: a new channel adds one"
        case 1: "1 folder, from your channels"
        default: "\(folders.count) folders, from your channels"
        }
    }

    private var agentsDetail: String {
        agents.isEmpty ? "None running" : agents.joined(separator: ", ")
    }

    private var granted: [AccessReach.Kind] { AccessReach.Kind.allCases.filter { reach.granted($0) } }
    private var suggested: [AccessReach.Kind] { AccessReach.Kind.allCases.filter { !reach.granted($0) } }

    private func loadMachines() async {
        if MachineSamples.enabled {
            machines = MachineSamples.machines()
            return
        }
        do {
            machines = try await api.machineList()
            machinesFailure = nil
        } catch {
            if MachineRules.isUnavailable(error) { machinesFailure = "This server has no remote machines set up" }
        }
    }

    private func load() async {
        reach = AccessReach.load()
        await loadMachines()
        if samples {
            channels = SidebarView.sampleChannels
            agents = ["opencode"]
            online = true
            return
        }
        do {
            let sessions = try await api.sessions()
            online = true
            var seen = Set<String>()
            agents = sessions.filter { $0.agent != "main" && $0.isLive }.map(\.agent).filter { seen.insert($0).inserted }
        } catch {
            online = false
        }
        if let list = try? await api.channels() { channels = list }
    }

    private func allow(_ k: AccessReach.Kind) async {
        if reach.denied(k) {
            if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
            return
        }
        await AccessReach.request(k)
        withAnimation(Motion.list.animation) { reach = AccessReach.load() }
    }
}

/// The Machines page, opened from its row (or its + to add one at once).
private struct MachinesOpen: Identifiable {
    let adding: Bool
    var id: Bool { adding }
}

/// The iPhone permissions voice needs, as the access page shows them.
struct AccessReach: Equatable {
    enum Kind: String, CaseIterable, Hashable {
        case microphone, speech

        var title: String { self == .microphone ? "Microphone" : "Speech recognition" }
        var systemImage: String { self == .microphone ? "mic" : "waveform" }
        var why: String { self == .microphone ? "For dictation and voice mode" : "Live captions for calls and dictation" }
        var grantedDetail: String { self == .microphone ? "Dictation and voice mode" : "On this iPhone" }
    }

    var microphone: AVAudioApplication.recordPermission
    var speech: SFSpeechRecognizerAuthorizationStatus

    static func load() -> AccessReach {
        AccessReach(microphone: AVAudioApplication.shared.recordPermission,
                    speech: SFSpeechRecognizer.authorizationStatus())
    }

    func granted(_ k: Kind) -> Bool {
        k == .microphone ? microphone == .granted : speech == .authorized
    }

    func denied(_ k: Kind) -> Bool {
        k == .microphone ? microphone == .denied : (speech == .denied || speech == .restricted)
    }

    static func request(_ k: Kind) async {
        switch k {
        case .microphone: _ = await AVAudioApplication.requestRecordPermission()
        case .speech: _ = await Voice.speechAuthorized()
        }
    }
}

private struct SidebarTightLabel: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 6) {
            configuration.icon.font(.system(size: 14, weight: .medium))
            configuration.title
        }
    }
}

/// A ticket: a rounded card with a notch in each side.
private struct SidebarTicket: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        let c: CGFloat = 3, n: CGFloat = 3
        p.move(to: CGPoint(x: r.minX + c, y: r.minY))
        p.addLine(to: CGPoint(x: r.maxX - c, y: r.minY))
        p.addQuadCurve(to: CGPoint(x: r.maxX, y: r.minY + c), control: CGPoint(x: r.maxX, y: r.minY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.midY - n))
        p.addArc(center: CGPoint(x: r.maxX, y: r.midY), radius: n, startAngle: .degrees(-90), endAngle: .degrees(90), clockwise: true)
        p.addLine(to: CGPoint(x: r.maxX, y: r.maxY - c))
        p.addQuadCurve(to: CGPoint(x: r.maxX - c, y: r.maxY), control: CGPoint(x: r.maxX, y: r.maxY))
        p.addLine(to: CGPoint(x: r.minX + c, y: r.maxY))
        p.addQuadCurve(to: CGPoint(x: r.minX, y: r.maxY - c), control: CGPoint(x: r.minX, y: r.maxY))
        p.addLine(to: CGPoint(x: r.minX, y: r.midY + n))
        p.addArc(center: CGPoint(x: r.minX, y: r.midY), radius: n, startAngle: .degrees(90), endAngle: .degrees(-90), clockwise: true)
        p.addLine(to: CGPoint(x: r.minX, y: r.minY + c))
        p.addQuadCurve(to: CGPoint(x: r.minX + c, y: r.minY), control: CGPoint(x: r.minX, y: r.minY))
        p.closeSubpath()
        return p
    }
}

/// Menu icons SF Symbols lack, drawn here and handed to the menu as
/// template images: a note with a folded corner, and a voice assistant.
@MainActor
enum SidebarMenuIcons {
    static let note = render {
        Path { p in
            let s: CGFloat = 18
            p.move(to: CGPoint(x: 4, y: 1))
            p.addLine(to: CGPoint(x: s - 4, y: 1))
            p.addQuadCurve(to: CGPoint(x: s - 1, y: 4), control: CGPoint(x: s - 1, y: 1))
            p.addLine(to: CGPoint(x: s - 1, y: 11))
            p.addLine(to: CGPoint(x: 11, y: s - 1))
            p.addLine(to: CGPoint(x: 4, y: s - 1))
            p.addQuadCurve(to: CGPoint(x: 1, y: s - 4), control: CGPoint(x: 1, y: s - 1))
            p.addLine(to: CGPoint(x: 1, y: 4))
            p.addQuadCurve(to: CGPoint(x: 4, y: 1), control: CGPoint(x: 1, y: 1))
            p.move(to: CGPoint(x: s - 1, y: 11))
            p.addLine(to: CGPoint(x: 13, y: 11))
            p.addQuadCurve(to: CGPoint(x: 11, y: 13), control: CGPoint(x: 11, y: 11))
            p.addLine(to: CGPoint(x: 11, y: s - 1))
        }
        .stroke(.black, style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
    }

    static let assistant = render {
        ZStack {
            Circle().stroke(.black, lineWidth: 1.6).frame(width: 17, height: 17)
            Path { p in
                p.move(to: CGPoint(x: 1.5, y: 10))
                p.addCurve(to: CGPoint(x: 16.5, y: 10), control1: CGPoint(x: 6, y: 4), control2: CGPoint(x: 11, y: 16))
            }
            .stroke(.black, style: StrokeStyle(lineWidth: 1.6, lineCap: .round))
        }
    }

    private static func render<V: View>(@ViewBuilder _ view: () -> V) -> UIImage {
        let r = ImageRenderer(content: view().frame(width: 18, height: 18))
        r.scale = 3
        let img = r.uiImage ?? UIImage()
        // Drawn in the text colour: menus tint template icons with the accent.
        return img.withTintColor(UIColor(Theme.text), renderingMode: .alwaysOriginal)
    }

    static func symbol(_ name: String, _ color: UIColor = UIColor(Theme.text)) -> UIImage {
        (UIImage(systemName: name) ?? UIImage()).withTintColor(color, renderingMode: .alwaysOriginal)
    }
}

// Reports load only when opened. No event subscriptions or badges during calls.
struct SessionBug: Decodable, Identifiable, Sendable {
    let id, title, source, last: String
    let count: Int
    let session, channel, plan, conversation: String?
    let codes: [Int]?
    let timeline: [Turn]?
    let trace: [Trace]?

    struct Turn: Decodable, Identifiable, Sendable {
        let id, at, status: String
        let request, result: String?
    }

    struct Trace: Decodable, Sendable {
        let at, event: String
    }

    static func timestamp(_ value: String) -> String {
        let date = try? Date(value, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true))
        return (date ?? (try? Date(value, strategy: .iso8601)))?.formatted(date: .abbreviated, time: .standard) ?? value
    }
}

private struct BugReportsPage: View {
    let api: API
    @Environment(\.dismiss) private var dismiss
    @State private var reports: [SessionBug]?
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            List {
                Section {
                    if let failure {
                        Text(failure).foregroundStyle(.red)
                        Button("Try again") { Task { await load() } }
                    } else if reports == nil {
                        ProgressView()
                    } else if reports?.isEmpty == true {
                        ContentUnavailableView("No recent reports", systemImage: "ladybug")
                    }
                    ForEach(reports ?? []) { report in
                        NavigationLink {
                            BugReportDetail(api: api, report: report)
                        } label: {
                            VStack(alignment: .leading, spacing: 5) {
                                Text(report.title).font(.headline)
                                Text("\(report.source) · \(SessionBug.timestamp(report.last))")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            if report.count > 1 { Text("×\(report.count)").foregroundStyle(.secondary) }
                        }
                        .swipeActions {
                            Button("Delete", role: .destructive) { Task { await remove(report) } }
                        }
                    }
                } footer: {
                    Text("Up to 100 reports stay on your server for seven days. Opening a report loads related chat excerpts or call events. Deleting a report leaves the original history intact.")
                }
            }
            .navigationTitle("Bug reports")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
            .task { await load() }
            .refreshable { await load() }
        }
    }

    private func load() async {
        do {
            let items: [SessionBug] = try await api.call("GET", "/bugs")
            guard !Task.isCancelled else { return }
            reports = items
            failure = nil
        } catch { if !Task.isCancelled { failure = error.localizedDescription } }
    }

    private func remove(_ report: SessionBug) async {
        do {
            let _: [String: Bool] = try await api.call("DELETE", "/bugs/" + report.id)
            reports?.removeAll { $0.id == report.id }
        } catch { failure = error.localizedDescription }
    }
}

private struct BugReportDetail: View {
    let api: API
    let report: SessionBug
    @State private var detail: SessionBug?
    @State private var failure: String?

    var body: some View {
        List {
            Section {
                Text(report.title).font(.headline)
                LabeledContent("Last seen", value: SessionBug.timestamp(report.last))
                LabeledContent("Source", value: report.source)
                LabeledContent("Occurrences", value: String(report.count))
                LabeledContent("Report", value: report.id)
                if let id = report.conversation { LabeledContent("Call", value: id) }
                if let id = report.channel { LabeledContent("Channel", value: id) }
                if let id = report.session { LabeledContent("Session", value: id) }
                if let id = report.plan { LabeledContent("Task", value: id) }
                if let codes = report.codes { LabeledContent("Error codes", value: codes.map { String($0) }.joined(separator: ", ")) }
            }
            if let failure { Text(failure).foregroundStyle(.red) }
            else if detail == nil { ProgressView() }
            if let turns = detail?.timeline {
                Section("Related turns") {
                    ForEach(turns) { turn in
                        VStack(alignment: .leading, spacing: 6) {
                            Text("\(SessionBug.timestamp(turn.at)) · \(turn.id) · \(turn.status)").font(.caption).foregroundStyle(.secondary)
                            if let request = turn.request { Text(verbatim: request).fontWeight(.medium) }
                            if let result = turn.result { Text(verbatim: result) }
                        }
                    }
                }
            }
            if let trace = detail?.trace {
                Section("Call events") {
                    ForEach(trace.indices, id: \.self) { i in
                        VStack(alignment: .leading) {
                            Text(verbatim: trace[i].event)
                            Text(SessionBug.timestamp(trace[i].at)).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
            }
        }
        .textSelection(.enabled)
        .navigationTitle("Report")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            do { detail = try await api.call("GET", "/bugs/" + report.id) }
            catch { if !Task.isCancelled { failure = error.localizedDescription } }
        }
    }
}
