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

/// The app's logo: an orange disc with a white wave across it.
struct SidebarLogo: View {
    var size: CGFloat = 26
    /// How far the wave runs, as a share of the disc.
    var span: CGFloat = 1.3

    var body: some View {
        ZStack {
            Circle().fill(Theme.accent).frame(width: size, height: size)
            SidebarWave()
                .stroke(.white, style: StrokeStyle(lineWidth: max(2, size * 0.085), lineCap: .round))
                .frame(width: size * span, height: size * 0.3)
        }
        .frame(width: size * max(span, 1), height: size)
        .accessibilityHidden(true)
    }
}

private struct SidebarWave: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        let steps = 40
        for i in 0...steps {
            let t = Double(i) / Double(steps)
            let x = r.minX + r.width * t
            let y = r.midY - sin(t * 2 * .pi) * r.height / 2
            if i == 0 { p.move(to: CGPoint(x: x, y: y)) } else { p.addLine(to: CGPoint(x: x, y: y)) }
        }
        return p
    }
}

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
    let close: () -> Void

    @State private var channels: [Channel] = []
    @State private var shown = false
    @State private var dragX: CGFloat = 0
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

    var body: some View {
        HStack(spacing: 0) {
            panel
                .frame(width: SB.panelWidth)
                .background(Theme.background.ignoresSafeArea())
            Color.black.opacity(0.35)
                .ignoresSafeArea()
                .contentShape(Rectangle())
                .onTapGesture(perform: close)
                .accessibilityLabel("Close sidebar")
                .accessibilityAddTraits(.isButton)
                .accessibilityIdentifier("sidebarDim")
        }
        .offset(x: dragX)
        .gesture(
            DragGesture(minimumDistance: 12)
                .onChanged { dragX = min(0, $0.translation.width) }
                .onEnded { v in
                    if v.translation.width < -80 || v.predictedEndTranslation.width < -160 {
                        close()
                    } else {
                        withAnimation(.snappy) { dragX = 0 }
                    }
                }
        )
        .task { await load() }
        .onAppear { withAnimation(.easeOut(duration: 0.25).delay(0.05)) { shown = true } }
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

    private var panel: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 0) {
                SidebarLogo(size: 26).frame(width: 44).padding(.leading, 20)
                Text("Switchboard")
                    .font(.system(size: 23, weight: .medium))
                    .foregroundStyle(Theme.text)
            }
            .frame(height: 52)
            .padding(.top, 21)
            Rectangle().fill(Color.white.opacity(0.12)).frame(height: 1)
                .padding(.horizontal, 20)
                .padding(.top, 3)

            everythingRow
                .padding(.top, 13)
                .padding(.bottom, 2)
            ForEach(Array(visible.enumerated()), id: \.element.id) { i, c in
                channelRow(c)
                    .opacity(shown ? 1 : 0)
                    .offset(x: shown ? 0 : -10)
                    .animation(.easeOut(duration: 0.22).delay(0.04 * Double(i)), value: shown)
            }
            newChannelRow
                .opacity(shown ? 1 : 0)
                .animation(.easeOut(duration: 0.22).delay(0.04 * Double(visible.count)), value: shown)
            Spacer(minLength: 0)
            Button {} label: {
                SidebarTicket()
                    .stroke(Theme.text, style: StrokeStyle(lineWidth: 1.6, lineJoin: .round))
                    .frame(width: 21, height: 16)
                    .overlay(
                        Path { p in p.move(to: CGPoint(x: 8, y: 4)); p.addLine(to: CGPoint(x: 8, y: 12)) }
                            .stroke(Theme.text, style: StrokeStyle(lineWidth: 1.6, lineCap: .round, dash: [2, 2.5]))
                            .frame(width: 21, height: 16)
                    )
                    .frame(width: 48, height: 48)
                    .background(Circle().fill(Color(white: 34 / 255)))
                    .overlay(Circle().stroke(Color.white.opacity(0.08), lineWidth: 1))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Offers")
            .padding(.leading, 16)
            .padding(.bottom, 4)
        }
        .id(revision)
    }

    private var visible: [Channel] { channels.filter { !$0.isArchived } }

    private func highlight(_ on: Bool) -> some View {
        ZStack {
            if on {
                RoundedRectangle(cornerRadius: 20, style: .continuous)
                    .fill(SB.highlight)
                    .matchedGeometryEffect(id: "sidebarSelection", in: ns)
            }
        }
    }

    private var everythingRow: some View {
        Button {
            withAnimation(.snappy(duration: 0.25)) { selected = nil }
            close()
        } label: {
            HStack(spacing: 0) {
                Image(systemName: "square.stack.3d.up")
                    .font(.system(size: 21, weight: .regular))
                    .foregroundStyle(Theme.accent)
                    .frame(width: 52)
                VStack(alignment: .leading, spacing: 1) {
                    Text("Everything")
                        .font(.system(size: 18.5, weight: .medium))
                        .foregroundStyle(Theme.text)
                    Text("Your main channel")
                        .font(.system(size: 12))
                        .foregroundStyle(SB.soft)
                }
                .padding(.leading, -4)
                Spacer(minLength: 0)
            }
            .frame(height: 52)
            .background(highlight(selected == nil))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 16)
        .accessibilityIdentifier("sidebar-everything")
    }

    private func channelRow(_ c: Channel) -> some View {
        let look = SidebarStore.look(c)
        let isOn = selected?.id == c.id
        return Button {
            withAnimation(.snappy(duration: 0.25)) { selected = c }
            close()
        } label: {
            HStack(spacing: 0) {
                SidebarBranch()
                    .stroke(SB.line, lineWidth: 1.2)
                    .frame(width: 16, height: 17)
                    .offset(y: -8.5)
                    .padding(.leading, 23)
                HStack(spacing: 0) {
                    SidebarGlyph(icon: look.icon, color: Color(sidebarHex: look.color), size: 22)
                        .frame(width: 40)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(SidebarStore.title(c))
                            .font(.system(size: 18.5, weight: .medium))
                            .foregroundStyle(Theme.text)
                        Text(SidebarStore.subtitle(c))
                            .font(.system(size: 12))
                            .foregroundStyle(SB.soft)
                            .lineLimit(1)
                    }
                    .padding(.trailing, 12)
                    Spacer(minLength: 0)
                }
                .frame(height: 52)
                .background(highlight(isOn))
            }
            .frame(height: 56)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 16)
        .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: 20, style: .continuous))
        .tint(Theme.text)
        .contextMenu {
            Button { instructionsFor = c } label: { Label { Text("Instructions") } icon: { Image(uiImage: SidebarMenuIcons.note) } }
            Button { customizeFor = c } label: { Label { Text("Customize #\(c.name)") } icon: { Image(uiImage: SidebarMenuIcons.symbol("paintpalette")) } }
            Button { Task { await op(c, "archive") } } label: { Label { Text("Archive") } icon: { Image(uiImage: SidebarMenuIcons.symbol("archivebox")) } }
            Divider()
            Button(role: .destructive) { deleting = c } label: { Label { Text("Delete") } icon: { Image(uiImage: SidebarMenuIcons.symbol("trash", UIColor(SB.destructive))) } }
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
    @Environment(\.dismiss) private var dismiss

    private let access: [(String, String?)] = [
        ("Files and docs", nil), ("Mail", nil), ("Calendar", nil), ("Team chat", nil),
        ("Payments", "Can't make purchases yet"),
    ]
    private let suggested: [(String, String, Color)] = [
        ("Email", "envelope.fill", Color(sidebarHex: "E5604E")),
        ("Office documents", "square.grid.2x2.fill", Color(sidebarHex: "E79A3B")),
        ("Shared calendar", "calendar", Color(sidebarHex: "619BE9")),
        ("Code hosting", "chevron.left.forwardslash.chevron.right", Color(sidebarHex: "9589E7")),
        ("Notes", "note.text", Color(sidebarHex: "D5B000")),
        ("Cloud storage", "externaldrive.fill", Color(sidebarHex: "4AB645")),
    ]

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                ZStack(alignment: .topLeading) {
                    VStack(spacing: 0) {
                        Circle().fill(Theme.bar)
                            .frame(width: 95, height: 95)
                            .overlay(SidebarLogo(size: 33, span: 1.8))
                        Text("Switchboard")
                            .font(.system(size: 21, weight: .medium))
                            .foregroundStyle(Theme.text)
                            .padding(.top, 11)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.top, 14)
                    Button { dismiss() } label: {
                        Image(systemName: "chevron.left")
                            .font(.system(size: 17, weight: .medium))
                            .foregroundStyle(Theme.text)
                            .frame(width: 43, height: 43)
                            .background(Circle().fill(Theme.bar))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Back")
                    .padding(.leading, 17)
                    .padding(.top, 9)
                }
                Text("What Switchboard has access to")
                    .font(.system(size: 17))
                    .foregroundStyle(Theme.secondary)
                    .padding(.leading, 32)
                    .padding(.top, 28)
                card {
                    ForEach(Array(access.enumerated()), id: \.offset) { i, row in
                        if i > 0 { separator }
                        HStack(spacing: 0) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(row.0).font(.system(size: 16.5, weight: .medium)).foregroundStyle(Theme.text)
                                if let sub = row.1 {
                                    Text(sub).font(.system(size: 14)).foregroundStyle(Theme.secondary)
                                }
                            }
                            Spacer()
                            Image(systemName: "plus")
                                .font(.system(size: 17, weight: .light))
                                .foregroundStyle(Theme.text)
                                .frame(width: 40, height: 40)
                                .overlay(Circle().stroke(Theme.secondary.opacity(0.6), style: StrokeStyle(lineWidth: 1, dash: [3, 3])))
                            Image(systemName: "chevron.right")
                                .font(.system(size: 14, weight: .medium))
                                .foregroundStyle(Theme.secondary)
                                .frame(width: 30)
                        }
                        .padding(.leading, 15)
                        .padding(.trailing, 14)
                        .frame(height: 72)
                    }
                }
                .padding(.top, 12)
                HStack {
                    Text("Suggested").font(.system(size: 17)).foregroundStyle(Theme.secondary)
                    Spacer()
                    Label("Search plugins", systemImage: "magnifyingglass")
                        .labelStyle(SidebarTightLabel())
                        .font(.system(size: 16))
                        .foregroundStyle(Theme.text.opacity(0.85))
                }
                .padding(.horizontal, 32)
                .padding(.top, 27)
                card {
                    ForEach(Array(suggested.enumerated()), id: \.offset) { i, row in
                        if i > 0 { separator }
                        HStack(spacing: 0) {
                            RoundedRectangle(cornerRadius: 11, style: .continuous)
                                .fill(Color(white: 0.08))
                                .frame(width: 40, height: 40)
                                .overlay(Image(systemName: row.1).font(.system(size: 18)).foregroundStyle(row.2))
                            Text(row.0)
                                .font(.system(size: 17, weight: .medium))
                                .foregroundStyle(Theme.text)
                                .padding(.leading, 12)
                            Spacer()
                            Text("Connect")
                                .font(.system(size: 16, weight: .medium))
                                .foregroundStyle(Theme.text)
                                .padding(.horizontal, 15)
                                .frame(height: 31)
                                .background(Capsule().fill(Color(white: 0.08)))
                                .overlay(Capsule().stroke(Color.white.opacity(0.12), lineWidth: 1))
                        }
                        .padding(.horizontal, 15)
                        .frame(height: 64)
                    }
                }
                .padding(.top, 8)
                .padding(.bottom, 30)
            }
        }
        .scrollIndicators(.hidden)
        .background(Theme.background.ignoresSafeArea())
        .presentationDetents([.large])
        .presentationBackground(Theme.background)
    }

    private var separator: some View {
        Rectangle().fill(Theme.separator).frame(height: 1).padding(.horizontal, 15)
    }

    private func card<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(spacing: 0, content: content)
            .background(RoundedRectangle(cornerRadius: 24, style: .continuous).fill(Theme.card))
            .padding(.horizontal, 17)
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
