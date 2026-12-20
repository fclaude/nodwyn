import Foundation

// The console's ways of saying things (dom.js, transcript.js), so the app
// says them in the same words.

func oneLine(_ value: String, _ limit: Int = 140) -> String {
    let flat = value.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
    return flat.count > limit ? String(flat.prefix(limit - 1)) + "…" : flat
}

func ago(_ when: Date?) -> String {
    guard let when else { return "" }
    let s = max(0, Date().timeIntervalSince(when))
    if s < 60 { return "just now" }
    if s < 3600 { return "\(Int(s / 60)) min ago" }
    if s < 86400 { return "\(Int(s / 3600)) h ago" }
    if s < 2 * 86400 { return "yesterday" }
    return when.formatted(.dateTime.month(.abbreviated).day())
}

func sizeOf(_ n: Int) -> String {
    if n < 1024 { return "\(n) B" }
    if n < 1024 * 1024 { return String(format: "%.1f kB", Double(n) / 1024) }
    return String(format: "%.1f MB", Double(n) / 1_048_576)
}

func basename(_ path: String) -> String {
    path.split(separator: "/").last.map(String.init) ?? path
}

func toolLabel(_ name: String) -> String {
    guard let r = name.range(of: "__"), r.lowerBound != name.startIndex else { return name }
    return "\(name[..<r.lowerBound])/\(name[r.upperBound...])"
}

func isMCP(_ name: String) -> Bool {
    guard let r = name.range(of: "__") else { return false }
    return r.lowerBound != name.startIndex
}

// usd writes a cost as the terminal clients do: ≈ marks an estimate.
func usd(_ c: Double, estimated: Bool) -> String {
    let s: String
    if c > 0 && c < 0.0001 { s = "<$0.0001" } else if c < 0.01 { s = String(format: "$%.4f", c) } else if c < 1 { s = String(format: "$%.3f", c) } else { s = String(format: "$%.2f", c) }
    return estimated ? "≈" + s : s
}

// spanWords says how long something took the way a person would.
func spanWords(_ ms: Double) -> String {
    if ms < 10000 { return String(format: "%.1f s", max(0, ms) / 1000) }
    let s = Int((ms / 1000).rounded())
    if s < 60 { return "\(s) s" }
    let m = s / 60
    if m < 60 { return s % 60 != 0 ? "\(m) m \(s % 60) s" : "\(m) m" }
    let h = m / 60
    return m % 60 != 0 ? "\(h) h \(m % 60) m" : "\(h) h"
}

func diffStats(_ detail: String) -> (plus: Int, minus: Int) {
    var plus = 0, minus = 0, inHunk = false
    for line in detail.split(separator: "\n", omittingEmptySubsequences: false) {
        if line.hasPrefix("@@") { inHunk = true }
        if line.hasPrefix("+") && (inHunk || !line.hasPrefix("+++")) { plus += 1 } else if line.hasPrefix("-") && (inHunk || !line.hasPrefix("---")) { minus += 1 }
    }
    return (plus, minus)
}

// argsObject reads a call's arguments, which arrive as an object or as its
// JSON text.
func argsObject(_ args: JSON) -> JSON {
    if case .string(let s) = args { return JSON.parse(Data(s.utf8)) ?? [:] }
    return args
}

private let targetKeys = ["path", "file", "dir", "pkg", "target", "url", "cmd", "name", "glob", "pattern", "query", "channel"]

// argSummary is a call's arguments in a line: the keys that name a target
// first, and short values only when one does.
func argSummary(_ args: JSON) -> String {
    var parsed = args
    if case .string(let s) = args {
        guard let p = JSON.parse(Data(s.utf8)) else { return oneLine(s) }
        parsed = p
    }
    guard case .object(let o) = parsed else { return oneLine(parsed.compact) }
    let rank: (String) -> Int = { k in targetKeys.firstIndex(of: k) ?? targetKeys.count }
    let entries = o.sorted { (a: (key: String, value: JSON), b: (key: String, value: JSON)) -> Bool in
        let ra: Int = rank(a.key)
        let rb: Int = rank(b.key)
        return ra != rb ? ra < rb : a.key < b.key
    }
    let named = entries.contains { targetKeys.contains($0.key) }
    // In steps with their types written out: as one chain, the Xcode of
    // GitHub's macOS runner gave up type-checking it in reasonable time.
    var values: [String] = []
    for entry in entries {
        let text: String
        if case .string(let s) = entry.value {
            text = s
        } else {
            text = entry.value.compact
        }
        let shown: Bool = !named || targetKeys.contains(entry.key) || text.count <= 48
        let empty: Bool = text == "" || text == "[]" || text == "{}" || text == "null"
        if shown && !empty {
            values.append(text)
        }
    }
    return oneLine(values.joined(separator: " "))
}

func callSummary(_ name: String, _ args: JSON) -> String {
    let a = argsObject(args)
    let searched = ["repo": "in the repository", "conversation": "in this conversation", "earlier": "in earlier tasks"]
    if name == "index-search", let q = a["query"].string {
        return ["“\(q)”", searched[a["scope"].str] ?? a["scope"].str, a["path"].str.isEmpty ? "" : "under \(a["path"].str)"].filter { !$0.isEmpty }.joined(separator: " ")
    }
    if name == "recall", !a["seq"].isNull {
        return ["seq \(a["seq"].str)", a["task"].str.isEmpty ? "" : "of task \(a["task"].str)", a["start"].str.isEmpty ? "" : "from line \(a["start"].str)"].filter { !$0.isEmpty }.joined(separator: " ")
    }
    if name == "index-update" { return a["path"].str.isEmpty ? "the whole repository" : "adding \(a["path"].str)" }
    return argSummary(args)
}

func commandLine(_ args: JSON) -> String {
    let a = argsObject(args)
    return ([a["cmd"].str] + a["args"].array.map(\.str)).filter { !$0.isEmpty }.joined(separator: " ")
}

// exitStatus reads what a command's result says, not what it means.
func exitStatus(_ value: String) -> Int? {
    for pattern in [#"^exit (-?\d+)"#, #""status"\s*(?:\.|:)\s*(-?\d+)"#] {
        if let re = try? NSRegularExpression(pattern: pattern), let m = re.firstMatch(in: value, range: NSRange(value.startIndex..., in: value)), let r = Range(m.range(at: 1), in: value) {
            return Int(value[r])
        }
    }
    return nil
}

// planSteps reads a recorded plan's numbered or bulleted lines as steps; a
// plan in prose is one step (log.GatePlan.Steps reads it the same way).
func planSteps(_ plan: String) -> [String] {
    let lines = plan.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    let marker = try! NSRegularExpression(pattern: #"^(\d+[.)]|[-*•])\s+"#)
    var steps: [String] = []
    for l in lines {
        let range = NSRange(l.startIndex..., in: l)
        if let m = marker.firstMatch(in: l, range: range), let r = Range(m.range, in: l) { steps.append(String(l[r.upperBound...])) }
    }
    if !steps.isEmpty { return steps }
    return lines.isEmpty ? [] : [lines.joined(separator: " ")]
}

// stepTitle is the clause of a step that names it.
func stepTitle(_ step: String) -> String {
    let s = step.trimmingCharacters(in: .whitespaces)
    var head = s
    if let r = s.range(of: #"(?:\s+—|\s+–|\s+--|\.\s|;\s)"#, options: .regularExpression) { head = String(s[..<r.lowerBound]).trimmingCharacters(in: .whitespaces) }
    if head.count > 80 {
        let cut = String(head.prefix(80))
        if let space = cut.lastIndex(of: " "), cut.distance(from: cut.startIndex, to: space) > 40 { return String(cut[..<space]) + " …" }
        return cut + " …"
    }
    return head.isEmpty ? s : head
}
