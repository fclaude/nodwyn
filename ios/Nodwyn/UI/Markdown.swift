import SwiftUI

// MarkdownView draws a reply as markdown.js does the console's: headings,
// paragraphs, lists, quotes, fenced code and tables as blocks, with inline
// emphasis, code and links. The text is the model's, so nothing in it is
// markup the app runs: links open only http and https addresses.
struct MarkdownView: View {
    var blocks: [MarkdownBlock]
    var size: CGFloat = 16

    init(text: String, size: CGFloat = 16) {
        self.blocks = MarkdownBlock.parse(text)
        self.size = size
    }

    init(blocks: [MarkdownBlock], size: CGFloat = 16) {
        self.blocks = blocks
        self.size = size
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                blockView(block)
            }
        }
        .environment(\.openURL, OpenURLAction { url in
            url.scheme == "http" || url.scheme == "https" ? .systemAction : .discarded
        })
    }

    @ViewBuilder
    private func blockView(_ block: MarkdownBlock) -> some View {
        switch block {
        case .heading(let level, let t):
            inline(t).font(Face.serif(level == 1 ? 24 : level == 2 ? 21 : 18, .semibold)).foregroundStyle(Ink.ink).padding(.top, 4)
        case .paragraph(let t):
            inline(t).font(Face.sans(size)).foregroundStyle(Ink.ink2).lineSpacing(3)
        case .list(let ordered, let items):
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(items.enumerated()), id: \.offset) { i, item in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(ordered ? "\(i + 1)." : "•").font(Face.sans(size)).foregroundStyle(Ink.faint).frame(minWidth: 16, alignment: .trailing)
                        inline(item).font(Face.sans(size)).foregroundStyle(Ink.ink2).lineSpacing(3)
                    }
                }
            }
        case .quote(let t):
            inline(t).font(Face.sans(size)).foregroundStyle(Ink.muted).padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(Ink.lineStrong).frame(width: 3) }
        case .code(let lang, let code):
            CodeBlock(code: code, label: lang)
        case .rule:
            Rectangle().fill(Ink.line).frame(height: 1)
        case .table(let rows):
            ScrollView(.horizontal, showsIndicators: false) {
                Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { r, row in
                        GridRow {
                            ForEach(Array(row.enumerated()), id: \.offset) { _, cell in
                                inline(cell).font(Face.sans(14, r == 0 ? .semibold : .regular)).foregroundStyle(Ink.ink2)
                            }
                        }
                        if r == 0 { Divider() }
                    }
                }
                .padding(10)
            }
            .background(Ink.surface, in: RoundedRectangle(cornerRadius: 8))
        }
    }

    private func inline(_ s: String) -> Text {
        let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace, failurePolicy: .returnPartiallyParsedIfPossible)
        guard var a = try? AttributedString(markdown: s, options: options) else { return Text(s) }
        for run in a.runs {
            if let intent = run.inlinePresentationIntent, intent.contains(.code) {
                a[run.range].font = Face.mono(size - 1)
                a[run.range].backgroundColor = Ink.surface2
            }
            if run.link != nil { a[run.range].foregroundColor = Ink.accentLink }
        }
        return Text(a)
    }
}

enum MarkdownBlock {
    case heading(Int, String)
    case paragraph(String)
    case list(Bool, [String])
    case quote(String)
    case code(String, String)
    case rule
    case table([[String]])

    static func parse(_ text: String) -> [MarkdownBlock] {
        var blocks: [MarkdownBlock] = []
        let lines = text.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")
        var i = 0
        var para: [String] = []
        func flush() {
            if !para.isEmpty { blocks.append(.paragraph(para.joined(separator: "\n"))) }
            para = []
        }
        func bullet(_ l: String) -> (Bool, String)? {
            let t = l.trimmingCharacters(in: .whitespaces)
            if let r = t.range(of: #"^[-*+•]\s+"#, options: .regularExpression) { return (false, String(t[r.upperBound...])) }
            if let r = t.range(of: #"^\d+[.)]\s+"#, options: .regularExpression) { return (true, String(t[r.upperBound...])) }
            return nil
        }
        while i < lines.count {
            let line = lines[i]
            let t = line.trimmingCharacters(in: .whitespaces)
            if t.hasPrefix("```") || t.hasPrefix("~~~") {
                flush()
                let fence = String(t.prefix(3))
                let lang = String(t.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                var code: [String] = []
                i += 1
                while i < lines.count, !lines[i].trimmingCharacters(in: .whitespaces).hasPrefix(fence) {
                    code.append(lines[i])
                    i += 1
                }
                blocks.append(.code(lang, code.joined(separator: "\n")))
                i += 1
                continue
            }
            if t.isEmpty {
                flush()
                i += 1
                continue
            }
            if let r = t.range(of: #"^#{1,6}\s+"#, options: .regularExpression) {
                flush()
                blocks.append(.heading(t[r].filter { $0 == "#" }.count, String(t[r.upperBound...])))
                i += 1
                continue
            }
            if t.range(of: #"^([-*_])(\s*\1){2,}$"#, options: .regularExpression) != nil {
                flush()
                blocks.append(.rule)
                i += 1
                continue
            }
            if t.hasPrefix("|"), i + 1 < lines.count, lines[i + 1].trimmingCharacters(in: .whitespaces).range(of: #"^\|?\s*:?-{2,}"#, options: .regularExpression) != nil {
                flush()
                var rows: [[String]] = []
                func cells(_ l: String) -> [String] {
                    var s = l.trimmingCharacters(in: .whitespaces)
                    if s.hasPrefix("|") { s.removeFirst() }
                    if s.hasSuffix("|") { s.removeLast() }
                    return s.components(separatedBy: "|").map { $0.trimmingCharacters(in: .whitespaces) }
                }
                rows.append(cells(t))
                i += 2
                while i < lines.count, lines[i].trimmingCharacters(in: .whitespaces).hasPrefix("|") {
                    rows.append(cells(lines[i]))
                    i += 1
                }
                blocks.append(.table(rows))
                continue
            }
            if t.hasPrefix(">") {
                flush()
                var q: [String] = []
                while i < lines.count, lines[i].trimmingCharacters(in: .whitespaces).hasPrefix(">") {
                    q.append(String(lines[i].trimmingCharacters(in: .whitespaces).dropFirst()).trimmingCharacters(in: .whitespaces))
                    i += 1
                }
                blocks.append(.quote(q.joined(separator: "\n")))
                continue
            }
            if let (ordered, first) = bullet(line) {
                flush()
                var items = [first]
                i += 1
                while i < lines.count {
                    if let (_, next) = bullet(lines[i]) {
                        items.append(next)
                    } else if !lines[i].trimmingCharacters(in: .whitespaces).isEmpty, lines[i].hasPrefix("  ") {
                        items[items.count - 1] += " " + lines[i].trimmingCharacters(in: .whitespaces)
                    } else { break }
                    i += 1
                }
                blocks.append(.list(ordered, items))
                continue
            }
            para.append(line)
            i += 1
        }
        flush()
        return blocks
    }
}

// CodeBlock is preformatted text that scrolls sideways rather than wrapping
// a long line into an unreadable column on a phone.
struct CodeBlock: View {
    var code: String
    var label = ""
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if !label.isEmpty {
                Text(label).font(Face.mono(12)).foregroundStyle(Ink.faint).padding(.horizontal, 12).padding(.top, 8)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                Text(code).font(Face.mono(13)).foregroundStyle(Ink.ink2).textSelection(.enabled).fixedSize(horizontal: true, vertical: false).padding(12)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Ink.codeBg, in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.line, lineWidth: 1))
    }
}
