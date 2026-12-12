import SwiftUI

// OWNER: agent "tasks" (docs/design/tasks.md). The Make tab.
//
// A card that sketches what you ask for while you type, then the files
// your sessions changed lately, newest first (tasks.md §9.4): the
// server's GET /files/recent. SB_SAMPLE_TASKS=1 shows the recording's
// sample files instead (120–122 s), for screenshots.

// MARK: - Model

/// A changed file as the server lists it.
struct RecentFile: Decodable, Hashable, Sendable {
    let path: String
    let rel: String
    let name: String
    let folder: String
    /// added, modified, deleted, renamed, untracked, committed.
    let change: String
    let modified: String
    var session: String? = nil
    var session_name: String? = nil
    var agent: String? = nil
    var channel: String? = nil
}

extension API {
    func recentFiles(limit: Int = 60) async throws -> [RecentFile] {
        let list: [RecentFile]? = try await call("GET", "/files/recent?limit=\(limit)")
        return list ?? []
    }
}

struct MakeFile: Identifiable, Hashable {
    enum Kind: Hashable {
        case markdown, patch, code, image, webPage
        /// A document; `preview`: a rendered first page is ready to show.
        case document(preview: Bool)
        /// A design, drawn by `DesignSketch` once its preview is ready.
        case design(Int)
    }

    let id: String
    let name: String
    /// "MD", "PATCH", "Design"…: the subtitle's first part and the type filter.
    let type: String
    let kind: Kind
    var at: Date? = nil
    /// Sample files carry a fixed age.
    var fixedAge: String? = nil
    /// The session that changed it, its name, and where it is.
    var session: String? = nil
    var place: String? = nil
    var path: String? = nil
    var deleted = false

    func subtitle(now: Date) -> String {
        let age = fixedAge ?? at.map { MakeFile.age($0, now: now) } ?? ""
        return [deleted ? "Deleted" : type, age, place ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// "now", "5 min ago", "20 hr ago", "2 days ago", "last wk", "3 wk ago".
    static func age(_ d: Date, now: Date) -> String {
        let s = max(0, now.timeIntervalSince(d))
        switch s {
        case ..<60: return "now"
        case ..<3600: return "\(Int(s / 60)) min ago"
        case ..<86400: return "\(Int(s / 3600)) hr ago"
        case ..<(2 * 86400): return "yesterday"
        case ..<(7 * 86400): return "\(Int(s / 86400)) days ago"
        case ..<(14 * 86400): return "last wk"
        default: return "\(Int(s / (7 * 86400))) wk ago"
        }
    }

    /// The tile and the type label from the file's extension.
    static func kind(forName name: String) -> (Kind, String) {
        let ext = (name as NSString).pathExtension.lowercased()
        switch ext {
        case "md", "markdown": return (.markdown, "MD")
        case "patch", "diff": return (.patch, "PATCH")
        case "html", "htm": return (.webPage, "Web page")
        case "png", "jpg", "jpeg", "gif", "svg", "webp", "heic": return (.image, ext.uppercased())
        case "pdf", "txt", "rtf", "doc", "docx", "pages": return (.document(preview: false), ext.uppercased())
        case "": return (.code, "File")
        default: return (.code, ext.uppercased())
        }
    }

    init(id: String, name: String, type: String, kind: Kind, at: Date? = nil, fixedAge: String? = nil) {
        self.id = id
        self.name = name
        self.type = type
        self.kind = kind
        self.at = at
        self.fixedAge = fixedAge
    }

    init(_ f: RecentFile) {
        let (kind, type) = Self.kind(forName: f.name)
        self.init(id: f.path, name: f.name, type: type, kind: kind, at: ServerTime.parse(f.modified))
        session = f.session
        let where_ = f.session_name.flatMap { $0.isEmpty ? nil : $0 } ?? URL(fileURLWithPath: f.folder).lastPathComponent
        place = where_
        path = f.path
        deleted = f.change == "deleted"
    }

    static let samples: [MakeFile] = [
        MakeFile(id: "f1", name: "design-notes.md", type: "MD", kind: .markdown, fixedAge: "20 hr ago"),
        MakeFile(id: "f2", name: "release-workflows.patch", type: "PATCH", kind: .patch, fixedAge: "2 days ago"),
        MakeFile(id: "f3", name: "Stalwart v1 cleanup runbook (TN-445)", type: "Document", kind: .document(preview: true),
                 fixedAge: "2 days ago"),
        MakeFile(id: "f4", name: "Feature Control Center", type: "Design", kind: .design(0), fixedAge: "3 days ago"),
        MakeFile(id: "f5", name: "dist download site", type: "Design", kind: .design(1), fixedAge: "3 days ago"),
        MakeFile(id: "f6", name: "Syntasync main screen", type: "Design", kind: .design(2), fixedAge: "last wk"),
        MakeFile(id: "f7", name: "3D Cube Trainer", type: "Web page", kind: .webPage, fixedAge: "2 wk ago"),
        MakeFile(id: "f8", name: "How to Solve a Rubik's Cube", type: "Document", kind: .document(preview: false),
                 fixedAge: "2 wk ago"),
    ]
}

/// The Make tab's own values (tasks.md §2.4, §3.4): one component only.
enum MakeLook {
    static let heroFill = Color(hex: 0x21120F)
    static let heroRim = Color(hex: 0x31241F)
    static let sendDim = Color(hex: 0x634B45)
    static let skeleton = Color(hex: 0x1F1F1F)
    static let tileFill = Color(hex: 0x161616)
    static let tileRim = Color(hex: 0x272727)
    static let documentFill = Color(hex: 0x09162A)
    static let documentGlyph = Theme.channel8
    static let designFill = Color(hex: 0x1B1440)
    static let designGlyph = Theme.channel9
}

// MARK: - The tab

struct MakeTab: View {
    /// nil: the paired server, as RootView makes it.
    var api: API? = Pairing.load().map { API(conn: Connection(base: $0.0.url, pin: $0.0.pin), token: $0.1) }

    @AppStorage("make.heroHidden") private var heroHidden = false
    @State private var files: [MakeFile] = []
    @State private var loaded = false
    @State private var grid = false
    @State private var searching = false
    @State private var query = ""
    @State private var sort = "Recent"
    @State private var type = "All types"
    /// How many design previews are ready (they swap in one by one).
    @State private var previews = 0
    @State private var now = Date()
    @FocusState private var searchFocus: Bool
    @Environment(\.openRoute) private var openRoute

    private static let sorts = ["Recent", "Name", "Type"]
    private var sample: Bool { TaskSamples.forced }

    private var shown: [MakeFile] {
        let list = files.filter { f in
            (type == "All types" || f.type == type) &&
                (query.isEmpty || f.name.localizedCaseInsensitiveContains(query))
        }
        switch sort {
        case "Name": return list.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        case "Type": return list.sorted { ($0.type, $0.name) < ($1.type, $1.name) }
        default: return list // newest first, as they come
        }
    }

    private var types: [String] {
        var seen: [String] = []
        for f in files where !seen.contains(f.type) { seen.append(f.type) }
        return ["All types"] + seen
    }

    var body: some View {
        ScrollViewReader { scroller in
            ZStack(alignment: .bottomTrailing) {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        Color.clear.frame(height: 0).id("top")
                        if loaded {
                            content
                                .transition(.opacity.animation(Motion.fade))
                        } else {
                            MakeSkeleton()
                                .transition(.opacity.animation(Motion.fade))
                        }
                        Color.clear.frame(height: 90)
                    }
                }
                .scrollIndicators(.hidden)
                .scrollClipDisabled()
                if loaded {
                    Button {
                        withAnimation(Motion.list.animation) { heroHidden = false }
                        withAnimation(Motion.panel.animation) { scroller.scrollTo("top", anchor: .top) }
                    } label: {
                        Image(systemName: "plus")
                            .font(.system(size: 15, weight: .regular))
                            .foregroundStyle(.white)
                            .frame(width: 48, height: 48)
                            .background(Theme.accentButton, in: Circle())
                    }
                    .accessibilityLabel("Make something")
                    .padding(.trailing, 19.5)
                    .padding(.bottom, 15)
                    .transition(.opacity.animation(Motion.fade))
                }
            }
        }
        .background(Theme.bg)
        .task { await run() }
        .accessibilityIdentifier("makeTab")
    }

    @ViewBuilder private var content: some View {
        if !heroHidden {
            MakeCard { withAnimation(Motion.list.animation) { heroHidden = true } }
                .padding(.horizontal, Theme.marginScreen)
                .padding(.top, 12)
                .transition(.opacity)
        }
        controls
        if files.isEmpty {
            MakeEmptyState()
                .padding(.horizontal, Theme.marginScreen)
                .padding(.top, 8)
        } else if grid {
            LazyVGrid(columns: [GridItem(.flexible(), spacing: 12), GridItem(.flexible(), spacing: 12)], spacing: 16) {
                ForEach(shown) { f in gridCell(f) }
            }
            .padding(.horizontal, Theme.marginScreen)
            .padding(.top, 6)
            .transition(.opacity)
        } else {
            LazyVStack(spacing: 0) {
                ForEach(shown) { f in
                    row(f).transition(.opacity.animation(.easeOut(duration: Motion.listInsertFade)))
                }
            }
            .transition(.opacity)
        }
    }

    // MARK: Loading

    private func run() async {
        if sample {
            // The recording: six files, then the two newest arrive (§6.10),
            // then the design previews swap in one by one (§6.8).
            try? await Task.sleep(for: .milliseconds(600))
            files = Array(MakeFile.samples.dropFirst(2))
            withAnimation(Motion.fade) { loaded = true }
            try? await Task.sleep(for: .milliseconds(400))
            withAnimation(Motion.list.animation) { files = MakeFile.samples }
            await showPreviews()
            return
        }
        await poll(every: 15) { await load() }
    }

    private func load() async {
        guard let api, let list = try? await api.recentFiles() else {
            if !loaded { withAnimation(Motion.fade) { loaded = true } }
            return
        }
        let next = list.map(MakeFile.init)
        now = Date()
        if !loaded {
            files = next
            withAnimation(Motion.fade) { loaded = true }
        } else if next != files {
            withAnimation(Motion.list.animation) { files = next }
        }
    }

    private func showPreviews() async {
        for _ in 0..<3 {
            try? await Task.sleep(for: .milliseconds(120))
            withAnimation(Motion.fade) { previews += 1 }
        }
    }

    // MARK: Controls

    private var controls: some View {
        VStack(spacing: 10) {
            HStack(spacing: 0) {
                Menu {
                    Picker("Sort", selection: Binding(get: { sort }, set: { v in withAnimation(Motion.list.animation) { sort = v } })) {
                        ForEach(Self.sorts, id: \.self) { Text($0).tag($0) }
                    }
                    .pickerStyle(.inline)
                } label: { menuLabel(sort) }
                .accessibilityIdentifier("makeSort")
                Menu {
                    Picker("Type", selection: Binding(get: { type }, set: { v in withAnimation(Motion.list.animation) { type = v } })) {
                        ForEach(types, id: \.self) { Text($0).tag($0) }
                    }
                    .pickerStyle(.inline)
                } label: { menuLabel(type) }
                .padding(.leading, 22)
                .accessibilityIdentifier("makeType")
                Spacer()
                Button {
                    withAnimation(Motion.morph.animation) { searching.toggle(); if !searching { query = "" } }
                    searchFocus = searching
                } label: {
                    Image(systemName: "magnifyingglass").font(.system(size: 17)).frame(width: 40, height: 44)
                }
                .accessibilityLabel("Search files")
                Button {
                    withAnimation(Motion.fade) { grid.toggle() }
                } label: {
                    Image(systemName: grid ? "list.bullet" : "square.on.square")
                        .font(.system(size: 16)).frame(width: 40, height: 44)
                }
                .accessibilityLabel(grid ? "Show as a list" : "Show as a grid")
            }
            .foregroundStyle(Theme.iconPrimary)
            .padding(.leading, 17.3).padding(.trailing, 6)
            if searching {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass").foregroundStyle(Theme.iconSecondary)
                    TextField("", text: $query, prompt: Text("Search files").foregroundStyle(Theme.textPlaceholder))
                        .focused($searchFocus).foregroundStyle(Theme.textPrimary)
                }
                .typeStyle(Typography.bodyLarge)
                .padding(.horizontal, 14).frame(height: 40)
                .modifier(TaskGlass(shape: Capsule(), fill: Theme.glassField))
                .padding(.horizontal, Theme.marginScreen)
                .transition(.opacity)
            }
        }
        .padding(.top, heroHidden ? 8 : 10)
        .padding(.bottom, 6)
    }

    private func menuLabel(_ text: String) -> some View {
        HStack(spacing: 8) {
            // 15 semibold: no token (calloutEmphasis's size at semibold), tasks.md §3.4.
            Text(text).font(.system(size: Typography.calloutEmphasis.size, weight: .semibold))
            TaskChevron(open: true)
        }
        .foregroundStyle(Theme.textPrimary)
    }

    // MARK: Rows

    private func row(_ f: MakeFile) -> some View {
        HStack(spacing: 0) {
            FileThumb(file: f, ready: previewReady(f))
                .frame(width: 96, height: 50.7)
            VStack(alignment: .leading, spacing: 2) {
                Text(f.name)
                    .typeStyle(Typography.body)
                    .foregroundStyle(f.deleted ? Theme.textTertiary : Theme.textPrimary)
                    .strikethrough(f.deleted, color: Theme.textTertiary)
                    .lineLimit(1)
                Text(f.subtitle(now: now))
                    .typeStyle(Typography.footnote)
                    .foregroundStyle(Theme.textSecondary)
                    .lineLimit(1)
            }
            .padding(.leading, 12.7)
            Spacer(minLength: 8)
            Menu { fileMenu(f) } label: {
                Image(systemName: "ellipsis")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(Theme.iconSecondary)
                    .frame(width: 36, height: 44)
            }
            .accessibilityLabel("More")
        }
        .padding(.leading, Theme.marginScreen).padding(.trailing, 4)
        .frame(height: 72)
        .contentShape(Rectangle())
        .onTapGesture { open(f) }
        .contextMenu { fileMenu(f) }
        .accessibilityIdentifier("file-\(f.id)")
    }

    @ViewBuilder private func fileMenu(_ f: MakeFile) -> some View {
        if f.session != nil {
            Button { open(f) } label: { Label("Open session", systemImage: "rectangle.portrait.and.arrow.forward") }
        }
        if let path = f.path {
            Button { UIPasteboard.general.string = path } label: { Label("Copy path", systemImage: "doc.on.doc") }
        }
        if f.session == nil && f.path == nil {
            Text("Sample file")
        }
    }

    /// The session that changed it opens (tasks.md §9.4).
    private func open(_ f: MakeFile) {
        guard let s = f.session else { return }
        openRoute(Route(id: s))
    }

    private func previewReady(_ f: MakeFile) -> Bool {
        if case .design(let n) = f.kind { return n < previews }
        return true
    }

    private func gridCell(_ f: MakeFile) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            FileThumb(file: f, ready: previewReady(f))
                .aspectRatio(1.4, contentMode: .fit)
            Text(f.name).typeStyle(Typography.body).foregroundStyle(Theme.textPrimary).lineLimit(1)
            Text(f.subtitle(now: now)).typeStyle(Typography.footnote).foregroundStyle(Theme.textSecondary).lineLimit(1)
        }
        .contentShape(Rectangle())
        .onTapGesture { open(f) }
        .contextMenu { fileMenu(f) }
    }
}

// MARK: - Loading and empty

/// Two grey cards side by side, the second off the right edge (§3.4).
private struct MakeSkeleton: View {
    var body: some View {
        HStack(spacing: 8) {
            ForEach(0..<2, id: \.self) { _ in
                RoundedRectangle(cornerRadius: Theme.radiusHint, style: .continuous)
                    .fill(MakeLook.skeleton)
                    .frame(width: 180, height: 160)
            }
        }
        .padding(.leading, 16.3)
        .padding(.top, 62)
        .frame(maxWidth: .infinity, alignment: .leading)
        .clipped()
        .accessibilityIdentifier("makeLoading")
    }
}

/// No changed files (tasks.md §9.4): the Tasks empty box, no button.
private struct MakeEmptyState: View {
    var body: some View {
        VStack(spacing: 0) {
            Image(systemName: "doc.on.doc")
                .font(.system(size: 30, weight: .light))
                .foregroundStyle(Theme.iconSecondary)
                .padding(.top, 26)
            Text("Nothing changed yet")
                .typeStyle(Typography.bodyLarge)
                .foregroundStyle(Theme.textPrimary)
                .padding(.top, 13.3)
            Text("Files your sessions change will show up here.")
                .typeStyle(Typography.subhead)
                .foregroundStyle(Theme.textSecondary)
                .multilineTextAlignment(.center)
                .padding(.top, 6)
                .padding(.horizontal, Theme.marginScreen)
                .padding(.bottom, 26)
        }
        .frame(maxWidth: .infinity)
        .overlay(
            RoundedRectangle(cornerRadius: Theme.radiusHint, style: .continuous)
                .strokeBorder(Theme.dashedRingOnBg, style: StrokeStyle(lineWidth: 1, dash: Theme.dashedRingDash)))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("makeEmpty")
    }
}

// MARK: - The sketch card

/// Asks what to make; as you type, a wireframe of it draws itself, then
/// "sent": the outline becomes a page that fills in line by line (§6.9).
private struct MakeCard: View {
    let close: () -> Void

    private let prompt = "A booking page for my bike shop"
    @State private var typed = 0
    @State private var caret = true
    @State private var draw: CGFloat = 0
    @State private var sent = false
    @State private var lines = 0

    var body: some View {
        VStack(spacing: 0) {
            ZStack(alignment: .topTrailing) {
                ZStack {
                    Wireframe(progress: draw)
                        .stroke(Theme.accent.opacity(0.85), style: StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round))
                        .opacity(sent ? 0 : 1)
                    GeneratedPage(lines: lines)
                        .opacity(sent ? 1 : 0)
                }
                .frame(width: 77, height: 105)
                .frame(maxWidth: .infinity)
                .padding(.top, 12)
                Button(action: close) {
                    Image(systemName: "xmark")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Theme.iconPrimary)
                        .frame(width: 40, height: 40)
                }
                .accessibilityLabel("Close")
                .padding(.trailing, 2)
                .padding(.top, 2)
            }
            HStack(spacing: 0) {
                HStack(spacing: 4) {
                    Image(systemName: "globe").font(.system(size: 9, weight: .medium))
                    Text("Web page").font(.system(size: Typography.caption2.size, weight: .medium))
                }
                .foregroundStyle(Theme.accentBright)
                .frame(width: 86, height: 20)
                .background(Theme.accentDeepFill, in: Capsule())
                .padding(.leading, 6.7)
                HStack(spacing: 1) {
                    Text(String(prompt.prefix(typed)))
                        .typeStyle(Typography.caption2)
                        .foregroundStyle(Theme.textPrimary)
                        .lineLimit(1)
                    Rectangle().fill(Theme.accent).frame(width: 1, height: 13).opacity(!sent && caret ? 1 : 0)
                }
                .padding(.leading, 6.3)
                Spacer(minLength: 4)
                Image(systemName: "arrow.up")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(.white.opacity(sent ? 0.45 : 1))
                    .frame(width: 23, height: 23)
                    .background(sent ? MakeLook.sendDim : Theme.accent, in: Circle())
                    .padding(.trailing, 5.5)
            }
            .frame(height: 34)
            .background(Theme.sheetCard, in: Capsule())
            .padding(.horizontal, Theme.marginScreen)
            .padding(.top, 9)
            .padding(.bottom, 8)
        }
        .frame(height: 171.7)
        .background(MakeLook.heroFill, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous).strokeBorder(MakeLook.heroRim, lineWidth: 1))
        .task { await animate() }
        .accessibilityIdentifier("makeHero")
    }

    private func animate() async {
        withAnimation(.easeInOut(duration: 0.5).repeatForever()) { caret = false }
        try? await Task.sleep(for: .milliseconds(300))
        for i in 1...prompt.count {
            if Task.isCancelled { return }
            typed = i
            withAnimation(.linear(duration: 0.033)) { draw = CGFloat(i) / CGFloat(prompt.count) }
            // The demo's own pace: ≈33 ms per character, spaces too (§6.9).
            try? await Task.sleep(for: .milliseconds(33))
        }
        try? await Task.sleep(for: .milliseconds(70))
        withAnimation(Motion.fade) { sent = true }
        for _ in 0..<3 {
            try? await Task.sleep(for: .milliseconds(160))
            withAnimation(Motion.fade) { lines += 1 }
        }
    }
}

/// The page after sending: a dark sheet, a white title bar, grey lines
/// appearing one by one.
private struct GeneratedPage: View {
    let lines: Int

    var body: some View {
        RoundedRectangle(cornerRadius: 8, style: .continuous)
            .fill(Theme.sheetCard)
            .overlay(alignment: .topLeading) {
                VStack(alignment: .leading, spacing: 7) {
                    Capsule().fill(Theme.onLight).frame(width: 43, height: 4)
                    ForEach(0..<3, id: \.self) { i in
                        Capsule().fill(Theme.textTertiary).frame(width: [52, 44, 56][i], height: 3)
                            .opacity(i < lines ? 1 : 0)
                    }
                }
                .padding(.leading, 9).padding(.top, 11)
            }
    }
}

/// A web page's outline: the frame, a title, text lines, a field and a
/// button, drawn in that order as `progress` goes from 0 to 1.
private struct Wireframe: Shape {
    var progress: CGFloat
    var animatableData: CGFloat {
        get { progress }
        set { progress = newValue }
    }

    func path(in r: CGRect) -> Path {
        let w = r.width, h = r.height
        var parts: [Path] = []
        parts.append(Path(roundedRect: r, cornerRadius: 8))
        func line(_ y: CGFloat, _ from: CGFloat, _ to: CGFloat) -> Path {
            var p = Path()
            p.move(to: CGPoint(x: r.minX + w * from, y: r.minY + h * y))
            p.addLine(to: CGPoint(x: r.minX + w * to, y: r.minY + h * y))
            return p
        }
        parts.append(line(0.13, 0.12, 0.70))
        parts.append(line(0.23, 0.12, 0.52))
        parts.append(line(0.37, 0.12, 0.88))
        parts.append(line(0.47, 0.12, 0.76))
        parts.append(Path(roundedRect: CGRect(x: r.minX + w * 0.12, y: r.minY + h * 0.56, width: w * 0.32, height: h * 0.10),
                          cornerRadius: h * 0.05))
        parts.append(Path(roundedRect: CGRect(x: r.minX + w * 0.12, y: r.minY + h * 0.72, width: w * 0.76, height: h * 0.18),
                          cornerRadius: 4))
        // Each part takes its share of the progress.
        var out = Path()
        let n = CGFloat(parts.count)
        for (i, p) in parts.enumerated() {
            let share = min(1, max(0, progress * n - CGFloat(i)))
            if share > 0 { out.addPath(p.trimmedPath(from: 0, to: share)) }
        }
        return out
    }
}

// MARK: - Thumbnails

private struct FileThumb: View {
    let file: MakeFile
    let ready: Bool

    var body: some View {
        ZStack {
            switch file.kind {
            case .markdown: iconTile("book")
            case .patch: iconTile("doc")
            case .code: iconTile("chevron.left.forwardslash.chevron.right")
            case .document(let preview):
                if preview {
                    Color(white: 0.985).overlay(alignment: .topLeading) {
                        DocThumbView(doc: TaskSamples.runbook)
                            .frame(width: 160, height: 90)
                            .scaleEffect(0.6, anchor: .topLeading)
                            .frame(width: 96, height: 54, alignment: .topLeading)
                    }
                    .clipped()
                } else {
                    MakeLook.documentFill
                        .overlay(Image(systemName: "doc.text").font(.system(size: 17)).foregroundStyle(MakeLook.documentGlyph))
                }
            case .webPage:
                Theme.accentDeepFill
                    .overlay(Image(systemName: "globe").font(.system(size: 17)).foregroundStyle(Theme.accentBright))
            case .image:
                MakeLook.designFill
                    .overlay(Image(systemName: "photo").font(.system(size: 17)).foregroundStyle(MakeLook.designGlyph))
            case .design(let n):
                if ready {
                    DesignSketch(style: n).transition(.opacity)
                } else {
                    MakeLook.designFill
                        .overlay(Image(systemName: "paintpalette").font(.system(size: 17)).foregroundStyle(MakeLook.designGlyph))
                        .transition(.opacity)
                }
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: Theme.radiusTile, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.radiusTile, style: .continuous).strokeBorder(MakeLook.tileRim, lineWidth: 1))
    }

    private func iconTile(_ icon: String) -> some View {
        MakeLook.tileFill
            .overlay(Image(systemName: icon).font(.system(size: 16, weight: .regular)).foregroundStyle(Theme.iconSecondary))
    }
}

/// A tiny drawing of a screen design.
private struct DesignSketch: View {
    let style: Int

    var body: some View {
        GeometryReader { g in
            let w = g.size.width, h = g.size.height
            switch style {
            case 0: // a dark control panel on light grey
                ZStack(alignment: .topLeading) {
                    Color(white: 0.93)
                    HStack(alignment: .top, spacing: 1.5) {
                        ForEach(0..<9, id: \.self) { i in
                            Rectangle().fill(Color(white: 0.08))
                                .frame(width: w * 0.075, height: i == 4 ? h * 0.62 : (i % 3 == 0 ? h * 0.3 : h * 0.22))
                        }
                    }
                    .padding(.leading, w * 0.13).padding(.top, h * 0.22)
                }
            case 1: // a light download page
                ZStack(alignment: .topLeading) {
                    Color(white: 0.95)
                    VStack(alignment: .leading, spacing: 2) {
                        RoundedRectangle(cornerRadius: 1).fill(Theme.link.opacity(0.6)).frame(width: w * 0.2, height: 3)
                        ForEach(0..<4, id: \.self) { _ in
                            RoundedRectangle(cornerRadius: 1).fill(Color(white: 0.7)).frame(width: w * 0.28, height: 2)
                        }
                    }
                    .padding(.leading, w * 0.25).padding(.top, h * 0.25)
                    RoundedRectangle(cornerRadius: 2).fill(.white)
                        .overlay(RoundedRectangle(cornerRadius: 2).stroke(Color(white: 0.8), lineWidth: 0.5))
                        .frame(width: w * 0.3, height: h * 0.6)
                        .offset(x: w * 0.6, y: h * 0.25)
                }
            default: // a dark app grid
                ZStack {
                    Color(white: 0.85)
                    LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 2), count: 4), spacing: 2) {
                        ForEach(0..<8, id: \.self) { i in
                            Rectangle().fill(Color(white: i % 3 == 0 ? 0.15 : 0.05)).frame(height: h * 0.3)
                        }
                    }
                    .padding(.horizontal, w * 0.18)
                }
            }
        }
    }
}
