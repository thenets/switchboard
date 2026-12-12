import SwiftUI
import UIKit

// The session page's Markdown and code blocks (sessions.md §2,
// session-native.md §3.4, §3.10): prose straight on the page in
// `transcript` 17/23.9, bold lead-ins, bullets at a 24 pt indent, inline
// code in `mono` on `codeInline`, fenced code in a `codeBlock`.

/// A small Markdown reader for replies: paragraphs, bullet and numbered
/// lists, headings, fenced code; bold, italics and `code` inline.
struct SessionMarkdown: View {
    let source: String
    var style: TypeStyle = Typography.transcript

    enum Block: Hashable {
        case paragraph(String)
        case heading(String)
        case bullet(String)
        case numbered(String, String)
        case code(String, language: String)
    }

    /// Paragraph gap: 41.3 baseline to baseline, ≈17.7 extra (sessions.md §2; no token, one-off).
    static let paragraphGap: CGFloat = 17.7
    /// Between list items: +3.8 over the line pitch (sessions.md §2).
    static let listGap: CGFloat = 3.8

    var body: some View {
        let blocks = Self.blocks(source)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { i, b in
                view(b)
                    .padding(.top, i == 0 ? 0 : gap(blocks[i - 1], b))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .textSelection(.enabled)
    }

    private func gap(_ a: Block, _ b: Block) -> CGFloat {
        switch (a, b) {
        case (.bullet, .bullet), (.numbered, .numbered): Self.listGap
        default: Self.paragraphGap
        }
    }

    @ViewBuilder private func view(_ b: Block) -> some View {
        switch b {
        case .paragraph(let s):
            inline(s)
        case .heading(let s):
            inline(s).fontWeight(.semibold)
        case .bullet(let s):
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text("•").font(style.font).foregroundStyle(Theme.textPrimary)
                    .frame(width: 24, alignment: .center)
                inline(s)
            }
        case .numbered(let n, let s):
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                Text(n).font(style.font).foregroundStyle(Theme.textPrimary)
                    .frame(width: 24, alignment: .leading)
                inline(s)
            }
        case .code(let s, let language):
            CodeBlock(text: s, highlightShell: ["sh", "bash", "shell", "zsh", "console"].contains(language),
                      wrap: true, copyInside: true)
        }
    }

    private func inline(_ s: String) -> some View {
        Text(Self.attributed(s, style: style))
            .typeStyle(style)
            .foregroundStyle(Theme.textPrimary)
            .tint(Theme.link)
            .fixedSize(horizontal: false, vertical: true)
    }

    static func attributed(_ s: String, style: TypeStyle = Typography.transcript) -> AttributedString {
        var a = (try? AttributedString(markdown: s, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(s)
        for run in a.runs {
            guard let intent = run.inlinePresentationIntent else { continue }
            if intent.contains(.code) {
                // `mono` on `codeInline`. A Text run can't take padding or a
                // radius; the chip's 3.5 pt sides are a thin space each side.
                a[run.range].font = Typography.mono.font
                a[run.range].backgroundColor = Theme.codeInline
            } else if intent.contains(.stronglyEmphasized) {
                a[run.range].font = Font.system(size: style.size, weight: .semibold)
            }
        }
        return a
    }

    static func blocks(_ text: String) -> [Block] {
        var out: [Block] = []
        var para: [String] = []
        var code: [String]?
        var language = ""
        func flush() {
            if !para.isEmpty { out.append(.paragraph(para.joined(separator: " "))); para = [] }
        }
        for raw in text.components(separatedBy: "\n") {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("```") {
                if let c = code {
                    out.append(.code(c.joined(separator: "\n"), language: language)); code = nil
                } else {
                    flush(); code = []
                    language = String(line.dropFirst(3)).trimmingCharacters(in: .whitespaces).lowercased()
                }
                continue
            }
            if code != nil { code!.append(raw); continue }
            if line.isEmpty { flush(); continue }
            if let r = line.range(of: #"^[-*•]\s+"#, options: .regularExpression) {
                flush(); out.append(.bullet(String(line[r.upperBound...]))); continue
            }
            if let r = line.range(of: #"^\d+[.)]\s+"#, options: .regularExpression) {
                flush()
                let n = line[..<r.upperBound].trimmingCharacters(in: .whitespaces)
                out.append(.numbered(n, String(line[r.upperBound...]))); continue
            }
            if let r = line.range(of: #"^#{1,6}\s+"#, options: .regularExpression) {
                flush(); out.append(.heading(String(line[r.upperBound...]))); continue
            }
            // A continuation line of a list item (indented in the source).
            if para.isEmpty, raw.hasPrefix("  "), let last = out.last {
                switch last {
                case .bullet(let s): out[out.count - 1] = .bullet(s + " " + line); continue
                case .numbered(let n, let s): out[out.count - 1] = .numbered(n, s + " " + line); continue
                default: break
                }
            }
            para.append(line)
        }
        if let c = code { out.append(.code(c.joined(separator: "\n"), language: language)) }
        flush()
        return out
    }
}

// MARK: - Code

/// Code text: 7 levels cooler than `textPrimary` (session-native.md §3.10; no token, one-off).
private let codeText = Color(hex: 0xE6E6EA)

/// A `codeBlock` with its 1 px `codeBlockRim`, `monoCode` 13/16.2 text
/// inset 16 × 12, shell strings and builtins tinted (session-native.md §3.10).
struct CodeBlock: View {
    let text: String
    var highlightShell = false
    /// The Bash sheet wraps at any character; prose code blocks scroll sideways.
    var wrap = true
    /// A copy button in the block's corner (prose); the Bash sheet puts it on the label line.
    var copyInside = false
    @Environment(\.displayScale) private var scale

    var body: some View {
        Group {
            if wrap {
                content.frame(maxWidth: .infinity, alignment: .leading)
            } else {
                ScrollView(.horizontal, showsIndicators: false) { content }
            }
        }
        .background(Theme.codeBlock, in: RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.radiusCard, style: .continuous)
            .strokeBorder(Theme.codeBlockRim, lineWidth: 1 / scale))
        .overlay(alignment: .topTrailing) {
            if copyInside { CopyButton(text: text).padding(.top, Theme.space8).padding(.trailing, Theme.space12) }
        }
    }

    private var content: some View {
        Text(highlightShell ? Self.highlighted(text) : AttributedString(text))
            .typeStyle(Typography.monoCode)
            .foregroundStyle(codeText)
            .fixedSize(horizontal: !wrap, vertical: true)
            .textSelection(.enabled)
            .padding(.horizontal, Theme.space16)
            .padding(.vertical, Theme.space12)
            .padding(.trailing, copyInside ? Theme.space24 : 0)
    }

    static func highlighted(_ s: String) -> AttributedString {
        var out = AttributedString()
        for t in NativeFormat.shellTokens(s) {
            switch t {
            case .plain(let p): out += AttributedString(p)
            case .string(let p):
                var a = AttributedString(p); a.foregroundColor = Theme.codeString; out += a
            case .keyword(let p):
                var a = AttributedString(p); a.foregroundColor = Theme.codeKeyword; out += a
            }
        }
        return out
    }
}

/// ⧉: copies the block (session-native.md §3.10).
struct CopyButton: View {
    let text: String
    @State private var copied = false

    var body: some View {
        Button {
            UIPasteboard.general.string = text
            copied = true
            Task { try? await Task.sleep(for: .seconds(1.2)); copied = false }
        } label: {
            Image(systemName: copied ? "checkmark" : "square.on.square")
                .font(.system(size: 15))
                .foregroundStyle(Theme.iconSecondary)
                .contentTransition(.opacity)
                .frame(width: 28, height: 28)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .animation(Motion.fade, value: copied)
        .accessibilityLabel("Copy")
    }
}
