import SwiftUI

struct Conversation: View {
    let source: FeedSource?
    @State private var entries = [FeedEntry]()
    @State private var loading = true
    @State private var unavailable = false
    @State private var following = true

    var body: some View {
        Group {
            if loading {
                ProgressView("Reading conversation…")
            } else if unavailable || source == nil {
                ContentUnavailableView("Conversation unavailable", systemImage: "text.bubble",
                    description: Text("This process is live, but no matching local transcript is available."))
            } else if entries.isEmpty {
                ContentUnavailableView("Waiting for messages", systemImage: "bubble.left.and.bubble.right")
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 16) {
                            ForEach(entries) { entry in
                                FeedRow(entry: entry).id(entry.id)
                            }
                            Color.clear.frame(height: 1).id("end")
                                .onAppear { following = true }
                                .onDisappear { following = false }
                        }
                        .padding(20)
                    }
                    .defaultScrollAnchor(.bottom)
                    .onChange(of: entries) {
                        if following { proxy.scrollTo("end", anchor: .bottom) }
                    }
                    .overlay(alignment: .bottomTrailing) {
                        if !following {
                            Button { proxy.scrollTo("end", anchor: .bottom) } label: {
                                Image(systemName: "arrow.down").padding(6)
                            }.clipShape(Circle()).help("Latest activity").padding()
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task(id: source) {
            guard let source else { loading = false; return }
            var lastRead: Date?
            while !Task.isCancelled {
                let previous = lastRead
                let (changed, stamp, next) = await Task.detached(priority: .utility) { () -> (Bool, Date?, [FeedEntry]?) in
                    let stamp = source.modified
                    if let stamp, stamp == previous { return (false, stamp, nil) }
                    return (true, stamp, try? Feed.read(source))
                }.value
                guard !Task.isCancelled else { return }
                if changed {
                    lastRead = next == nil ? nil : stamp
                    if let next, next != entries { entries = next }
                    unavailable = next == nil
                }
                loading = false
                try? await Task.sleep(for: .seconds(2))
            }
        }
    }
}

private struct FeedRow: View {
    let entry: FeedEntry
    @State private var expanded = false

    var body: some View {
        if entry.kind == .tool {
            DisclosureGroup(isExpanded: $expanded) {
                VStack(alignment: .leading, spacing: 8) {
                    if !entry.text.isEmpty { toolText("Input", entry.text) }
                    if let result = entry.result, !result.isEmpty { toolText("Result", result) }
                }
                .frame(maxWidth: .infinity, alignment: .leading).padding(.top, 8)
            } label: {
                HStack {
                    Label(entry.label, systemImage: "terminal").fontWeight(.medium).lineLimit(1)
                    Spacer()
                    if let status = entry.status { Text(status.capitalized).foregroundStyle(.secondary) }
                }
            }
            .padding(12)
            .background(.quaternary.opacity(0.45), in: RoundedRectangle(cornerRadius: 10))
        } else {
            VStack(alignment: .leading, spacing: 6) {
                Text(entry.label).font(.callout.bold()).foregroundStyle(.secondary)
                message.textSelection(.enabled).lineSpacing(3)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(entry.kind == .user ? 14 : 0)
            .background(entry.kind == .user ? Color.accentColor.opacity(0.1) : .clear,
                        in: RoundedRectangle(cornerRadius: 12))
        }
    }

    private var message: Text {
        if entry.kind == .assistant, entry.text.utf8.count < 64000,
           !entry.text.contains("```"),
           let content = try? AttributedString(markdown: entry.text,
               options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)) {
            return Text(content)
        }
        return Text(verbatim: entry.text)
    }

    private func toolText(_ heading: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(heading).font(.caption.bold()).foregroundStyle(.secondary)
            Text(verbatim: String(value.prefix(16000))).font(.system(.callout, design: .monospaced))
                .textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            if value.utf8.count > 16000 && value.count > 16000 {
                Text("Showing the first 16,000 characters").font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}
