import Foundation

// DiffRow is one line of a unified diff as the console's parseDiff reads it
// (prompts.js): the number shown, and the line of the file as it is now
// that a review comment names, which a removed line has none of.
struct DiffRow: Equatable {
    var kind: String // hunk, add, del, ctx, note
    var n: String
    var sign: String
    var text: String
    var line: Int?

    static func parse(_ detail: String) -> [DiffRow] {
        var rows: [DiffRow] = []
        var old = 0, new = 0, inHunk = false
        for line in detail.components(separatedBy: "\n") {
            // The two file headers come before the first hunk. After it, a
            // line that starts with +++ or --- is an added or removed line.
            if !inHunk && (line.hasPrefix("---") || line.hasPrefix("+++")) { continue }
            if let m = line.wholeMatch(of: /@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)/) {
                inHunk = true
                old = Int(m.output.1) ?? 0
                new = Int(m.output.2) ?? 0
                let rest = String(m.output.3).trimmingCharacters(in: .whitespaces)
                rows.append(DiffRow(kind: "hunk", n: "", sign: "", text: rest.isEmpty ? "⋯" : rest))
            } else if line.hasPrefix("+") {
                rows.append(DiffRow(kind: "add", n: String(new), sign: "+", text: String(line.dropFirst()), line: inHunk ? new : nil))
                new += 1
            } else if line.hasPrefix("-") {
                rows.append(DiffRow(kind: "del", n: String(old), sign: "−", text: String(line.dropFirst())))
                old += 1
            } else if line.hasPrefix("\\") {
                continue
            } else if inHunk && line.hasPrefix(" ") {
                rows.append(DiffRow(kind: "ctx", n: new > 0 ? String(new) : "", sign: "", text: String(line.dropFirst()), line: new > 0 ? new : nil))
                new += 1
                old += 1
            } else if !line.isEmpty {
                // A note in parentheses (a binary file, a diff too large to
                // show) names no line.
                rows.append(DiffRow(kind: "note", n: "", sign: "", text: line))
            }
        }
        return rows
    }
}

// Review is the comments a person writes on a worktree's changes before
// sending them as one message (worktree.review), as the console's Review
// keeps them: by file and line of the file as it is now, or on a whole file.
// It is kept on the task, so closing the changes keeps the drafts.
struct Review: Equatable {
    struct Comment: Equatable {
        var path: String
        var line: Int? // nil for the whole file
        var text: String
    }

    var comments: [Comment] = []
    var note = ""

    var isEmpty: Bool { comments.isEmpty }

    // add keeps a comment unless it says nothing.
    mutating func add(path: String, line: Int?, text: String) {
        let said = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !path.isEmpty, !said.isEmpty else { return }
        comments.append(Comment(path: path, line: line, text: said))
    }

    mutating func clear() {
        comments = []
        note = ""
    }

    // lines are the lines of a file that have a comment, to mark them.
    func lines(in path: String) -> Set<Int> {
        Set(comments.filter { $0.path == path }.compactMap(\.line))
    }

    // params are worktree.review's: the daemon numbers and groups the
    // comments itself. A comment on a whole file has no line, and the text
    // of a line is never sent (protocol.md): it is file content, which
    // would reach the model with the person's authority.
    func params(id: String) -> JSON {
        var p: [String: JSON] = [
            "id": .string(id),
            "comments": .array(comments.map { c in
                var o: [String: JSON] = ["path": .string(c.path), "text": .string(c.text)]
                if let line = c.line { o["line"] = .number(Double(line)) }
                return .object(o)
            }),
        ]
        let note = note.trimmingCharacters(in: .whitespacesAndNewlines)
        if !note.isEmpty { p["note"] = .string(note) }
        return .object(p)
    }
}

// changedFiles is what a task changed, from its totals: the host's comparison
// at the end of its last turn (turn.changes) with what was written where that
// does not look, or, in a task with none, the writes nodwyn allowed, as the
// console's Changes lists them (taskchanges.js).
func changedFiles(_ totals: JSON) -> [(path: String, word: String)] {
    let files = totals["files"]
    if files.isNull { return totals["changes"].array.map { ($0["path"].str, "allowed") } }
    let words = ["A": "added", "M": "modified", "D": "deleted"]
    let compared = files["files"].array.map { ($0["path"].str, words[$0["status"].str] ?? $0["status"].str) }
    return compared + files["outside"].array.map { ($0.str, "written") }
}
