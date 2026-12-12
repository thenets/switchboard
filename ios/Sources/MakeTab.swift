import SwiftUI

// OWNER: agent "tasks" (docs/duet-ui.md). The Make tab.
//
// All sample data, after the reference recording (120–122 s): a card that
// sketches what you ask for while you type, then your recent files.

struct MakeFile: Identifiable, Hashable {
    enum Kind: Hashable { case markdown, patch, document, design(Int), webPage }
    let id: String
    let name: String
    let type: String
    let age: String
    let kind: Kind

    var subtitle: String { "\(type) · \(age)" }

    static let samples: [MakeFile] = [
        MakeFile(id: "f1", name: "design-notes.md", type: "MD", age: "20 hr ago", kind: .markdown),
        MakeFile(id: "f2", name: "release-workflows.patch", type: "PATCH", age: "2 days ago", kind: .patch),
        MakeFile(id: "f3", name: "Stalwart v1 cleanup runbook (TN-445)", type: "Document", age: "2 days ago", kind: .document),
        MakeFile(id: "f4", name: "Feature Control Center", type: "Design", age: "3 days ago", kind: .design(0)),
        MakeFile(id: "f5", name: "dist download site", type: "Design", age: "3 days ago", kind: .design(1)),
        MakeFile(id: "f6", name: "Syntasync main screen", type: "Design", age: "last wk", kind: .design(2)),
        MakeFile(id: "f7", name: "3D Cube Trainer", type: "Web page", age: "2 wk ago", kind: .webPage),
        MakeFile(id: "f8", name: "How to Solve a Rubik's Cube", type: "Document", age: "2 wk ago", kind: .document),
    ]
}

struct MakeTab: View {
    @State private var showCard = true
    @State private var grid = false
    @State private var searching = false
    @State private var query = ""
    @State private var sort = "Recent"
    @State private var type = "All types"
    @State private var thumbsReady = false
    @FocusState private var searchFocus: Bool

    private var files: [MakeFile] {
        MakeFile.samples.filter { f in
            (type == "All types" || f.type == type) &&
                (query.isEmpty || f.name.localizedCaseInsensitiveContains(query))
        }
    }

    var body: some View {
        ZStack(alignment: .bottomTrailing) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if showCard {
                        MakeCard { withAnimation(.snappy) { showCard = false } }
                            .padding(.horizontal, 16)
                            .padding(.top, 12)
                            .transition(.asymmetric(insertion: .opacity,
                                                    removal: .opacity.combined(with: .scale(scale: 0.96, anchor: .top))))
                    }
                    controls
                    if grid {
                        LazyVGrid(columns: [GridItem(.flexible(), spacing: 12), GridItem(.flexible(), spacing: 12)],
                                  spacing: 16) {
                            ForEach(files) { f in gridCell(f) }
                        }
                        .padding(.horizontal, 16)
                        .padding(.top, 6)
                        .transition(.opacity)
                    } else {
                        LazyVStack(spacing: 0) {
                            ForEach(files) { f in row(f) }
                        }
                        .transition(.opacity)
                    }
                    Color.clear.frame(height: 90)
                }
            }
            .scrollIndicators(.hidden)
            Button {} label: {
                Image(systemName: "plus")
                    .font(.system(size: 25, weight: .regular))
                    .foregroundStyle(.white)
                    .frame(width: 52, height: 52)
                    .background(Theme.accent, in: Circle())
                    .shadow(color: .black.opacity(0.35), radius: 8, y: 3)
            }
            .accessibilityLabel("Make something")
            .padding(.trailing, 16)
            .padding(.bottom, 13)
        }
        .background(Theme.background)
        .task {
            // The design previews render a moment after the list shows.
            try? await Task.sleep(for: .milliseconds(700))
            withAnimation(.easeInOut(duration: 0.35)) { thumbsReady = true }
        }
        .accessibilityIdentifier("makeTab")
    }

    private var controls: some View {
        VStack(spacing: 10) {
            HStack(spacing: 22) {
                Menu {
                    ForEach(["Recent", "Name", "Type"], id: \.self) { s in Button(s) { sort = s } }
                } label: { menuLabel(sort) }
                Menu {
                    ForEach(["All types", "Document", "Design", "Web page", "MD", "PATCH"], id: \.self) { t in
                        Button(t) { withAnimation(.snappy) { type = t } }
                    }
                } label: { menuLabel(type) }
                Spacer()
                Button {
                    withAnimation(.snappy) { searching.toggle(); if !searching { query = "" } }
                    searchFocus = searching
                } label: {
                    Image(systemName: "magnifyingglass").font(.system(size: 18)).frame(width: 36, height: 44)
                }
                .accessibilityLabel("Search files")
                Button {
                    withAnimation(.snappy) { grid.toggle() }
                } label: {
                    Image(systemName: grid ? "list.bullet" : "square.grid.2x2")
                        .font(.system(size: 17)).frame(width: 36, height: 44)
                }
                .accessibilityLabel(grid ? "Show as a list" : "Show as a grid")
                .padding(.leading, -12)
            }
            .foregroundStyle(Theme.text)
            .padding(.leading, 16).padding(.trailing, 8)
            if searching {
                HStack(spacing: 8) {
                    Image(systemName: "magnifyingglass").foregroundStyle(Theme.secondary)
                    TextField("Search files", text: $query).focused($searchFocus).foregroundStyle(Theme.text)
                }
                .font(.system(size: 17))
                .padding(.horizontal, 14).frame(height: 40)
                .background(Theme.field, in: Capsule())
                .padding(.horizontal, 16)
                .transition(.move(edge: .top).combined(with: .opacity))
            }
        }
        .padding(.top, showCard ? 16 : 8)
        .padding(.bottom, 8)
    }

    private func menuLabel(_ text: String) -> some View {
        HStack(spacing: 8) {
            Text(text).font(.system(size: 16, weight: .medium))
            Image(systemName: "chevron.down").font(.system(size: 12, weight: .semibold))
        }
        .foregroundStyle(Theme.text)
    }

    private func row(_ f: MakeFile) -> some View {
        HStack(spacing: 13) {
            FileThumb(file: f, ready: thumbsReady)
                .frame(width: 96, height: 50)
            VStack(alignment: .leading, spacing: 3) {
                Text(f.name)
                    .font(.system(size: 15.5))
                    .foregroundStyle(Theme.text)
                    .lineLimit(1)
                Text(f.subtitle)
                    .font(.system(size: 13.5))
                    .foregroundStyle(TaskColors.faint)
            }
            Spacer(minLength: 8)
            Menu {
                Button("Share") {}
                Button("Rename") {}
                Button("Delete", role: .destructive) {}
            } label: {
                Image(systemName: "ellipsis")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(Theme.secondary)
                    .frame(width: 36, height: 44)
            }
        }
        .padding(.leading, 16).padding(.trailing, 6)
        .frame(height: 72)
        .contentShape(Rectangle())
        .accessibilityIdentifier("file-\(f.id)")
    }

    private func gridCell(_ f: MakeFile) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            FileThumb(file: f, ready: thumbsReady)
                .aspectRatio(1.4, contentMode: .fit)
            Text(f.name).font(.system(size: 16)).foregroundStyle(Theme.text).lineLimit(1)
            Text(f.subtitle).font(.system(size: 14)).foregroundStyle(TaskColors.faint)
        }
    }
}

// MARK: - The sketch card

/// Asks what to make; as you type, a wireframe of it draws itself.
private struct MakeCard: View {
    let close: () -> Void

    private let prompt = "A booking page for my bike shop"
    @State private var typed = 0
    @State private var caret = true
    @State private var draw: CGFloat = 0

    var body: some View {
        VStack(spacing: 0) {
            ZStack(alignment: .topTrailing) {
                Wireframe(progress: draw)
                    .stroke(Theme.accent.opacity(0.85), style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round))
                    .frame(width: 78, height: 105)
                    .frame(maxWidth: .infinity)
                    .padding(.top, 15)
                Button(action: close) {
                    Image(systemName: "xmark")
                        .font(.system(size: 17, weight: .regular))
                        .foregroundStyle(Theme.text.opacity(0.8))
                        .frame(width: 40, height: 40)
                }
                .accessibilityLabel("Close")
                .padding(.trailing, 2)
                .padding(.top, 2)
            }
            HStack(spacing: 5) {
                HStack(spacing: 4) {
                    Image(systemName: "globe").font(.system(size: 11))
                    Text("Web page").font(.system(size: 12.5))
                }
                .foregroundStyle(Theme.accent)
                .padding(.horizontal, 8).frame(height: 22)
                .background(Theme.accentDeep.opacity(0.35), in: Capsule())
                HStack(spacing: 1) {
                    Text(String(prompt.prefix(typed)))
                        .font(.system(size: 12))
                        .foregroundStyle(Theme.text)
                        .lineLimit(1)
                    Rectangle().fill(Theme.accent).frame(width: 1.2, height: 14).opacity(caret ? 1 : 0)
                }
                Spacer(minLength: 4)
                Image(systemName: "arrow.up")
                    .font(.system(size: 12, weight: .bold))
                    .foregroundStyle(.white.opacity(0.9))
                    .frame(width: 26, height: 26)
                    .background(Theme.accent.opacity(typed == prompt.count ? 1 : 0.75), in: Circle())
            }
            .padding(.leading, 6).padding(.trailing, 4)
            .frame(height: 32)
            .background(Color.black.opacity(0.28), in: Capsule())
            .overlay(Capsule().stroke(Color.white.opacity(0.06)))
            .padding(.horizontal, 16)
            .padding(.top, 13)
            .padding(.bottom, 11)
        }
        .frame(height: 171)
        .background(
            LinearGradient(colors: [Color(red: 44 / 255, green: 27 / 255, blue: 21 / 255),
                                    Color(red: 33 / 255, green: 22 / 255, blue: 18 / 255)],
                           startPoint: .top, endPoint: .bottom),
            in: RoundedRectangle(cornerRadius: 22, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 22, style: .continuous).stroke(Color.white.opacity(0.05)))
        .task { await animate() }
    }

    private func animate() async {
        withAnimation(.easeInOut(duration: 0.5).repeatForever()) { caret = false }
        try? await Task.sleep(for: .milliseconds(500))
        for i in 1...prompt.count {
            if Task.isCancelled { return }
            typed = i
            withAnimation(.easeOut(duration: 0.12)) { draw = CGFloat(i) / CGFloat(prompt.count) }
            try? await Task.sleep(for: .milliseconds(prompt[prompt.index(prompt.startIndex, offsetBy: i - 1)] == " " ? 110 : 65))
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
            case .document:
                if file.id == "f3" {
                    Color(white: 0.985).overlay(alignment: .topLeading) {
                        DocThumbView(doc: TaskSamples.runbook)
                            .frame(width: 160, height: 90)
                            .scaleEffect(0.6, anchor: .topLeading)
                            .frame(width: 96, height: 54, alignment: .topLeading)
                    }
                    .clipped()
                } else {
                    iconTile("doc.text")
                }
            case .webPage:
                Color(red: 58 / 255, green: 24 / 255, blue: 20 / 255)
                    .overlay(Image(systemName: "globe").font(.system(size: 20)).foregroundStyle(Theme.accent))
            case .design(let n):
                if ready {
                    DesignSketch(style: n).transition(.opacity)
                } else {
                    Color(red: 34 / 255, green: 24 / 255, blue: 72 / 255)
                        .overlay(Image(systemName: "paintpalette").font(.system(size: 20))
                            .foregroundStyle(Color(red: 170 / 255, green: 150 / 255, blue: 1)))
                        .transition(.opacity)
                }
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: 9, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).stroke(Color.white.opacity(0.06)))
    }

    private func iconTile(_ icon: String) -> some View {
        Color(red: 26 / 255, green: 26 / 255, blue: 25 / 255)
            .overlay(Image(systemName: icon).font(.system(size: 19, weight: .light)).foregroundStyle(Color(white: 0.72)))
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
                        RoundedRectangle(cornerRadius: 1).fill(Color.blue.opacity(0.5)).frame(width: w * 0.2, height: 3)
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
