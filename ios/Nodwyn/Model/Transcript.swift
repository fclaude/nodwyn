import Foundation

// TNode is one thing a transcript shows, in a tree as transcript.js builds
// its DOM: a turn holds prose, notes and folds, a fold holds groups of
// calls, a group holds rows. Nodes are changed in place as events arrive
// (a call's row gets its result), so they are references; the transcript's
// version tells the view to draw again.
final class TNode: Identifiable {
    enum Kind {
        case user // the person's message
        case attached // files attached before a message
        case agent // nodwyn's turn
        case prose // the model's reply, in Markdown
        case streaming // a reply arriving
        case thinking
        case activity // the "Activity" fold of routine work
        case group // Looked around, Edited, Ran commands
        case call // a row inside a group: a read or a command
        case step // a write or another call, with its result
        case audit // a note, behind Activity or in view
        case marker // a line between turns: Resumed, Run · turn 2
        case usage // the token line
    }

    let id = UUID()
    let kind: Kind
    var label = ""
    var what = ""
    var names = ""
    var text = ""
    var detail = "" // what a disclosure shows when opened
    var failedCount = ""
    var cls = "" // bad, warn, aside, harness, skipped, ok, failed
    var mono = ""
    var result = ""
    var note = ""
    var open = false
    var icon = ""
    // turn is, on the person's message, the seq a turn.snapshot names for
    // it: the workspace before it is kept, so the message offers Undo
    // (ADR 65). 0 when nothing was kept.
    var turn = 0
    var children: [TNode] = []
    weak var parent: TNode?
    // A reply's text does not change once recorded, so its Markdown is read
    // once rather than at every redraw of the transcript.
    lazy var blocks: [MarkdownBlock] = MarkdownBlock.parse(text)

    init(_ kind: Kind, label: String = "", text: String = "") {
        self.kind = kind
        self.label = label
        self.text = text
    }

    func append(_ nodes: TNode...) {
        for n in nodes {
            n.parent?.children.removeAll { $0 === n }
            n.parent = self
            children.append(n)
        }
    }

    func remove() {
        parent?.children.removeAll { $0 === self }
        parent = nil
    }
}

private let readName = try! NSRegularExpression(pattern: #"(^|[-_/.])(read|list|find|grep|search|get|show|status|outline|log|diff|query|fetch|lookup|view|notes|events|info)([-_.]|$)"#)
private let writes: Set<String> = ["fs-write", "fs-edit", "doc-export"]
private let looks: Set<String> = ["recall", "index-update"]
private let indexing: Set<String> = ["index-search", "index-update"]

private func category(_ name: String) -> String {
    if writes.contains(name) { return "write" }
    if name == "shell-exec" { return "command" }
    if readName.firstMatch(in: name, range: NSRange(name.startIndex..., in: name)) != nil || looks.contains(name) { return "read" }
    return "other"
}

private func lookKind(_ name: String) -> String {
    if name == "recall" { return "recall" }
    if name == "index-update" { return "index" }
    if name.range(of: "grep|search|find|query|lookup", options: .regularExpression) != nil { return "search" }
    if name.contains("list") { return "list" }
    if name.range(of: "read|show|view|get|fetch", options: .regularExpression) != nil { return "read" }
    return "other"
}

private func describe(_ counts: [String: Int]) -> String {
    var parts: [String] = []
    func n(_ c: Int, _ one: String, _ many: String) -> String { c == 1 ? one : many.replacingOccurrences(of: "#", with: String(c)) }
    if let c = counts["read"] { parts.append(n(c, "read 1 file", "read # files")) }
    if let c = counts["search"] { parts.append(n(c, "searched once", c == 2 ? "searched twice" : "searched # times")) }
    if let c = counts["list"] { parts.append(n(c, "listed 1 folder", "listed # folders")) }
    if let c = counts["recall"] { parts.append(n(c, "recalled 1 event", "recalled # events")) }
    if let c = counts["index"] { parts.append(n(c, "updated the index", "updated the index # times")) }
    if let c = counts["other"] { parts.append(n(c, "1 other look", "# other looks")) }
    if let c = counts["failed"] { parts.append(n(c, "1 failed", "# failed")) }
    return parts.joined(separator: " · ")
}

private func brief(_ text: String) -> Bool {
    let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
    return t.count <= 240 && !t.contains("\n\n") && !t.contains("```")
}

private let auditLabels: [String: String] = [
    "turn.checkpoint": "Budget checkpoint answered",
    "approval.change": "Standing answer changed",
    "binding.change": "Credential binding changed",
    "summary": "Summary written",
    "summary.drop": "Summary revoked",
    "cred.register": "Credential registered",
    "context.narrow": "Started a focused context",
    "context.widen": "Back to the whole conversation",
    "context.fold": "Folded a focused context away",
    "run.checkpoint": "Run checkpoint answered",
    "note": "Note",
]

func indexLine(_ p: JSON) -> String {
    func files(_ n: Int) -> String { "\(n) file\(n == 1 ? "" : "s")" }
    var parts = ["read \(files(p["read"].int ?? 0))"]
    if let r = p["removed"].int, r > 0 { parts.append("\(r) removed") }
    if let s = p["skipped"].int, s > 0 { parts.append("\(s) skipped") }
    let refused = p["refused"].array.map(\.str)
    if !refused.isEmpty { parts.append("left out by the guard: \(refused.joined(separator: ", "))") }
    if let u = p["unread"].int, u > 0 { parts.append("\(files(u)) still to read") }
    if p["partial"].bool { parts.append("the repository is larger than an index holds") }
    return "Index updated: \(parts.joined(separator: " · ")) · holds \(files(p["files"].int ?? 0)) · \(String(format: "%.1f", (p["ms"].double ?? 0) / 1000)) s"
}

// Transcript turns events into turns, as transcript.js does: the user's
// message opens a turn, and everything the harness does in reply belongs to
// it. Calls that only look fold into one line, as do writes in a row and
// commands in a row; routine activity shares a further fold, so the
// conversation foregrounds what the person and the model say.
@MainActor
@Observable
final class Transcript {
    private(set) var nodes: [TNode] = []
    private(set) var version = 0
    // from is the first node the page draws: a long conversation opens on
    // its latest entries, and gives the ones before them when asked.
    private(set) var from = 0
    static let page = 30
    var shown: [TNode] { Array(nodes.dropFirst(from)) }
    @ObservationIgnored private let root = TNode(.marker)

    @ObservationIgnored private var turn: TNode?
    @ObservationIgnored private var fold: TNode?
    @ObservationIgnored private var group: (el: TNode, counts: [String: Int], tools: [String], servers: Set<String>)?
    @ObservationIgnored private var writeGroup: (el: TNode, fold: TNode?, files: [String], failed: Int)?
    @ObservationIgnored private var commandGroup: CommandGroup?
    @ObservationIgnored private var marks: (el: TNode, list: [JSON])?
    @ObservationIgnored private var call: Call?
    @ObservationIgnored private var openCalls: [String: Call] = [:]
    @ObservationIgnored private var narrowed: [String] = []
    @ObservationIgnored private var streamText: TNode?
    @ObservationIgnored private var streamFold: TNode?
    @ObservationIgnored private var streamThinking: TNode?
    @ObservationIgnored private var thought: TNode?
    @ObservationIgnored private var usage: TNode?
    @ObservationIgnored private var tokens = Tokens()
    // The run being drawn: its task in the person's words, the turn whose
    // message comes next, and whether its checkpoint said why it stopped.
    @ObservationIgnored private var runTask = ""
    @ObservationIgnored private var runTurn = 0
    @ObservationIgnored private var runStopped = false

    final class CommandGroup {
        var el: TNode
        var fold: TNode?
        var done = 0, failed = 0
        var ms: Double = 0
        var startedAt: Date?
        var waiting = false
        init(el: TNode, fold: TNode?) { self.el = el; self.fold = fold }
    }

    final class Call {
        var id: String, name: String, kind: String
        var node: TNode
        var fold: TNode?
        var command = ""
        var waiting = false
        var judged = false
        var decision = ""
        var commandGroup: CommandGroup?
        var inWriteGroup = false
        init(id: String, name: String, kind: String, node: TNode, fold: TNode?) { self.id = id; self.name = name; self.kind = kind; self.node = node; self.fold = fold }
    }

    struct Tokens {
        var input = 0.0, output = 0.0, ms = 0.0, wall = 0.0, cachedIn = 0.0, cached = 0.0, estCachedIn = 0.0, estCached = 0.0, cost = 0.0
        var priced = 0, unpriced = 0, requests = 0, unreported = 0
        var estimated = false
        var largest = 0.0, reasoning = 0.0
    }

    var empty: Bool { !nodes.contains { $0.kind == .user || $0.kind == .agent } }

    func reset() {
        from = 0
        root.children = []
        runTask = ""
        runTurn = 0
        runStopped = false
        endTurn()
        narrowed = []
        publish()
    }

    // render draws a batch of records and publishes once.
    func render(_ events: [JSON]) {
        for e in events { draw(e) }
        publish()
    }

    func publish() {
        nodes = root.children
        version += 1
    }

    // showLatest draws the last entries of what was just read, and keep of
    // the ones that were drawn before it was read again.
    func showLatest(keep: Int = 0) { from = max(0, nodes.count - keep - Self.page) }

    func showEarlier() { from = max(0, from - Self.page) }

    private func endTurn() {
        turn = nil
        fold = nil
        group = nil
        writeGroup = nil
        marks = nil
        call = nil
        openCalls = [:]
        streamText = nil
        streamFold = nil
        streamThinking = nil
        thought = nil
        usage = nil
        commandGroup = nil
    }

    private func agent() -> TNode {
        if let turn { return turn }
        let t = TNode(.agent, label: "nodwyn")
        root.append(t)
        turn = t
        return t
    }

    @discardableResult
    private func activity(_ nodes: TNode...) -> TNode {
        if fold == nil {
            let f = TNode(.activity, label: "Activity")
            agent().append(f)
            fold = f
        }
        for n in nodes { fold!.append(n) }
        paintActivity()
        return fold!
    }

    // paintActivity writes what a fold holds on its row.
    private func paintActivity(_ f: TNode? = nil) {
        guard let f = f ?? fold else { return }
        var parts: [String] = []
        var notes = 0, calls = 0, failed = 0
        for node in f.children {
            switch node.kind {
            case .group:
                let what = node.what.components(separatedBy: " · ").filter { $0.range(of: #"^\d+ failed$"#, options: .regularExpression) == nil }.joined(separator: " · ")
                parts.append([node.label, what].filter { !$0.isEmpty }.joined(separator: ": "))
                failed += node.children.filter { $0.cls == "failed" }.count
            case .audit: notes += 1
            case .step:
                calls += 1
                if node.cls == "failed" { failed += 1 }
            default: break
            }
        }
        if notes > 0 { parts.insert("\(notes) \(notes == 1 ? "note" : "notes")", at: 0) }
        if calls > 0 { parts.append("\(calls) \(calls == 1 ? "call" : "calls")") }
        if let c = call, c.fold === f, !c.command.isEmpty { parts.append("\(c.command) · \(c.waiting ? "waiting for your answer" : "running…")") }
        f.what = parts.isEmpty ? "Tokens and timing" : parts.joined(separator: " · ")
        f.failedCount = failed > 0 ? "\(failed) failed" : ""
    }

    @discardableResult
    private func audit(_ label: String, _ payload: JSON? = nil, cls: String = "", outside: Bool? = nil) -> TNode {
        let node = TNode(.audit, label: label)
        node.cls = cls
        if let payload, !payload.isNull { node.detail = payload.pretty }
        if outside ?? (cls == "bad" || cls == "warn") {
            fold = nil
            agent().append(node)
        } else {
            activity(node)
        }
        group = nil
        writeGroup = nil
        marks = nil
        commandGroup = nil
        return node
    }

    private func absorb() {
        guard let g = writeGroup, let f = g.fold else { return }
        fold = f
        if let i = f.children.firstIndex(where: { $0 === g.el }) {
            let after = f.children[(i + 1)...].filter { $0 !== usage }
            for n in after { g.el.append(n) }
        }
        thought = nil
    }

    private func skip(_ name: String, _ reason: String) {
        if let last = fold?.children.last, last.cls == "skipped", last.note == reason {
            last.names += "\n" + toolLabel(name)
            let tools = last.names.split(separator: "\n")
            last.label = "\(tools.count) calls skipped: \(reason)"
            last.detail = last.names
            return
        }
        let note = audit("\(toolLabel(name)) skipped: \(reason)", cls: "skipped")
        note.note = reason
        note.names = toolLabel(name)
        note.detail = note.names
    }

    func draw(_ event: JSON) {
        let p = event["payload"]
        let kind = event["kind"].str
        switch kind {
        case "user.msg":
            endTurn()
            narrowed = []
            // A run sends its task again each turn, with what the harness
            // tells the model about runs: the person wrote it once.
            let run = runTurn
            runTurn = 0
            if run > 1 { break }
            let t = TNode(.user, label: "You", text: run > 0 ? runTask : p["text"].str)
            if let last = root.children.last, last.kind == .attached {
                t.children = last.children
                last.remove()
            }
            root.append(t)
        case "attach":
            endTurn()
            var holder = root.children.last
            if holder?.kind != .attached {
                let actor = p["actor"].str
                let by = actor.hasPrefix("workflow ") ? "Attached by workflow “\(actor.dropFirst(9))”" : "You attached"
                holder = TNode(.attached, label: by)
                root.append(holder!)
            }
            let chip = TNode(.marker, label: p["name"].string ?? basename(p["path"].str))
            chip.what = [p["type"].str, p["bytes"].int.map { sizeOf($0) } ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
            holder!.append(chip)
        case "harness.msg":
            audit("nodwyn told the model", p.first("text", "Text"), cls: "harness")
        case "stream.text":
            if streamText == nil, let agentName = asideAgent() {
                streamText = TNode(.streaming)
                streamFold = audit("\(agentName) is replying…")
                streamFold?.append(streamText!)
            } else if streamText == nil {
                fold = nil
                let s = TNode(.streaming)
                agent().append(s)
                streamText = s
                group = nil
                commandGroup = nil
            }
            streamText?.text += p.first("Text", "text").str
            if let f = streamFold { f.detail = streamText?.text ?? "" }
        case "stream.thinking":
            if streamThinking == nil {
                let t = TNode(.thinking, label: "Thinking…")
                agent().append(t)
                streamThinking = t
            }
            streamThinking?.text += p.first("Text", "text").str
        case "llm.resp":
            llmResp(p)
        case "tool.call":
            toolCall(p)
            if let c = call { openCalls[p["id"].str] = c }
        case "guard.decision":
            decision(p)
        case "index.update":
            if let c = call, indexing.contains(c.name) { c.node.detail = indexLine(p) + "\n\n" + c.node.detail } else { audit(indexLine(p), p) }
        case "tool.result":
            toolResult(p)
        case "gate.plan":
            let steps = planSteps(p["plan"].str)
            let noul = p["noul"].str
            let n = steps.count
            let label: String
            switch noul {
            case "plan", "required": label = "Made a plan\(n > 0 ? " · \(n) steps" : "")\(p["score"].double.map { $0 != 0 ? String(format: " · scored %.2f", $0) : "" } ?? "")"
            case "carried": label = "Went on with the plan · \(p["marks"].array.count) of \(n) steps marked"
            case "model": label = "Wrote its plan\(n > 0 ? " · \(n) steps" : "")"
            case "proceed": label = "No plan needed for this"
            default: label = "Planned without the plan judge"
            }
            let detail = p["plan"].str.isEmpty ? p["reason"] : p["plan"]
            audit(label, detail.str.isEmpty ? nil : detail)
        case "run.state":
            // Why a run ended is said once: by its checkpoint, when that
            // ended it.
            endTurn()
            let said = runStopped
            runStopped = false
            let alone = p["unattended"].bool ? "Unattended run" : "Run"
            if p["status"].str == "running" {
                runTask = p["task"].str
                audit("\(alone) started\(p["auto_approve"].bool ? ": ordinary questions are answered yes" : p["unattended"].bool ? ": questions are answered no" : "")", p, outside: true)
            } else if p["status"].str == "completed" { audit("\(alone) finished: the model says the work is done", p, outside: true) } else if !said { audit("\(alone) stopped: \(p["reason"].str.isEmpty ? p["status"].str : p["reason"].str)", p, cls: "bad") }
        case "run.checkpoint":
            runStopped = !p["allowed"].bool
            if p["actor"].str == "unattended" { audit("\(p["allowed"].bool ? "Went on" : "Stopped") by itself: \(p["reason"].str)", p, cls: p["allowed"].bool ? "" : "bad") } else { audit(auditLabels[kind]!, p) }
        case "plan.step":
            if marks == nil {
                let el = TNode(.audit)
                activity(el)
                group = nil
                writeGroup = nil
                commandGroup = nil
                marks = (el, [])
            }
            marks!.list.append(p)
            marks!.el.label = marksLabel(marks!.list)
            let notes = marks!.list.filter { !$0["note"].str.isEmpty }.map { "\($0["step"].str). \($0["note"].str)" }.joined(separator: "\n")
            marks!.el.detail = notes
        case "run.turn":
            endTurn()
            runTurn = runTask.isEmpty ? 0 : p["number"].int ?? 0
            root.append(TNode(.marker, label: "Run · turn \(p["number"].str)"))
        case "eval.req":
            let actor = p["actor"].str
            let note = audit(actor == "workflow" || actor == "scheduler" ? "The schedule evaluated Scheme" : "You evaluated Scheme", outside: true)
            note.detail = p["source"].str
            note.mono = "scheme"
        case "eval.result":
            audit(p["error"].str.isEmpty ? "Evaluation finished" : "Evaluation failed", p["error"].str.isEmpty ? (p["value"].isNull ? "(no value)" : p["value"]) : p["error"], cls: p["error"].str.isEmpty ? "" : "bad")
        case "error":
            audit("Stopped: \(p.first("Err", "err").string ?? "an error")", cls: "bad")
        case "output":
            audit("Output", p.first("Text", "text"))
        case "turn.end":
            let outcome = p["outcome"].str
            if !outcome.isEmpty && outcome != "completed" {
                let words = ["stopped": "Stopped", "hard_budget": "Stopped at a hard budget limit", "spend_limit": "Stopped at the spend limit", "canceled": "Stopped: canceled", "error": "Stopped by an error"]
                audit(words[outcome] ?? "Turn ended: \(outcome)", p["error"].str.isEmpty ? nil : p["error"], cls: outcome == "error" ? "bad" : "", outside: true)
                if !p["where"].str.isEmpty { audit("Where it stopped: \(p["where"].str)", outside: true) }
            }
            endTurn()
        case "session.resume":
            endTurn()
            // One that a run began or ended with stopped nothing: the run's
            // own lines say what changed.
            if !p["moved"].bool { root.append(TNode(.marker, label: "Resumed")) }
        case "session.model":
            let what = "\(p["model"].str)\(p["effort"].str.isEmpty ? "" : " · \(p["effort"].str) effort")"
            audit(p["queued"].bool ? "Next message: \(what)" : "Model: \(what)")
        case "session.judge":
            audit(!p["server"].str.isEmpty ? "Judge: \(p["server"].str)\(p["model"].str.isEmpty ? "" : " · \(p["model"].str)")\(p["host"].str.isEmpty ? "" : " at \(p["host"].str)")" : "No judge: you answer the commands")
        case "session.schedule":
            audit(p["removed"].bool ? "Schedule removed" : "Schedule: \(p["words"].string ?? "\(p["repeat"].str) from \(p["at"].str)")\(p["paused"].bool ? " · paused" : "")\(p["cost"].bool ? " · up to $\(p["cost"].str) a run" : "")", p)
        case "schedule.run":
            endTurn()
            let due = parseTime(p["due"].str)?.formatted(date: .abbreviated, time: .shortened) ?? p["due"].str
            let started = parseTime(p["started"].str)?.formatted(date: .abbreviated, time: .shortened) ?? p["started"].str
            let head = p["workflow"].bool ? "Workflow run · \(p["event"].string ?? "an event")" : p["manual"].bool ? "Run now" : "Scheduled run"
            root.append(TNode(.marker, label: "\(head) · due \(due) · started \(started)\(p["missed"].bool ? " · includes \(p["missed"].str) missed time(s)" : "")"))
        case "schedule.skip":
            endTurn()
            let m = TNode(.marker, label: "Scheduled time skipped: \(p["reason"].str)\(p["missed"].bool ? " · includes \(p["missed"].str) missed time(s)" : "")")
            m.cls = "warn"
            root.append(m)
        case "context.handover":
            audit("Prepared a handover for the next scheduled run", p)
        case "session.limits":
            if case .bool(let on) = p["on"] { audit(on ? "Limits: on, turns stop at the limits in Settings" : "Limits: off, turns run as long as they need", p, cls: on ? "" : "warn") } else { audit("Limits: \(limitsText(p))", p) }
        case "context.narrow":
            if !p["lasting"].bool { narrowed.append(p["agent"].str) }
            if p["lasting"].bool { audit("The conversation goes on from here\(p["agent"].str.isEmpty ? "" : " (\(p["agent"].str))")") } else { audit(auditLabels[kind]!, p) }
        case "jev.req":
            let u = p["usage"]
            let k = p["tool"].str.replacingOccurrences(of: "judge-", with: "")
            let used = u.isNull ? "" : " · \(Int(u["input_tokens"].double ?? 0)) → \(Int(u["output_tokens"].double ?? 0)) tokens\(u["cost"].double.map { " · " + usd($0, estimated: true) } ?? "")"
            if !p["ok"].bool && u.isNull { audit("The judge (\(k)) did not answer: \(p["error"].string ?? "no answer")", cls: "bad") } else { audit("Asked the judge (\(k))\(used)", ["model": p["model"], "answer": p["answer"], "origin": p["origin"], "error": p["error"]]) }
        case "context.compact":
            func n(_ v: JSON) -> String { "~\(Int(v.double ?? 0).formatted())" }
            let why = ["auto": "past \(n(p["threshold"])) tokens", "command": "/compact", "requested": "asked for by the strategy"][p["trigger"].str] ?? p["trigger"].str
            if !p["compacted"].bool { audit("Compaction (\(why)) gave up: no handover note came back, so the turn goes on in the full context of \(n(p["before_tokens"])) tokens", cls: "bad") } else {
                audit("Compacted the conversation (\(why)): context \(n(p["before_tokens"])) → \(n(p["after_tokens"])) tokens", .string("Handover note: \(Int(p["note_tokens"].double ?? 0)) tokens\(p["truncated"].bool ? ", cut short at the output limit" : "")"), cls: p["truncated"].bool ? "bad" : "")
            }
        case "egress.check":
            if !p["bound"].bool { audit("Refused to send \(p["class"].string ?? "a credential") to \(p["host"].string ?? "that host")", p["reason"].isNull ? p : p["reason"], cls: "bad") }
        case "mcp.egress":
            if p["dropped"].bool { audit("\(p["server"].str): \(p["dropped"].str) more connection attempts were not recorded", p, cls: "bad") } else if !p["allowed"].bool { audit("\(p["server"].str) could not reach \(p["host"].str)\(p["port"].bool ? ":\(p["port"].str)" : "")", p["reason"].isNull ? p : p["reason"], cls: "bad") }
        case "turn.snapshot":
            // The message that began the turn is the last one shown; it
            // offers to put the folder back as it was before it.
            if let you = root.children.last(where: { $0.kind == .user }), you.turn == 0 { you.turn = p["turn"].int ?? 0 }
        case "box.egress":
            // The work box (ADR 65): a host a command was refused, and the
            // first connection to each host it reached, which is what left
            // the box.
            let to = "\(p["host"].str)\(p["port"].bool ? ":\(p["port"].str)" : "")"
            if p["dropped"].bool { audit("The work box: \(p["dropped"].str) more connections were not recorded", p, cls: "bad") } else if !p["allowed"].bool { audit("The work box was refused \(to)", p["reason"].isNull ? p : p["reason"], cls: "bad") } else { audit("The work box reached \(to)", p) }
        case "browser.egress":
            if p["dropped"].bool { audit("The browser: \(p["dropped"].str) more requests and connections were not recorded", p, cls: "bad") } else if !p["allowed"].bool && !p["proxy"].bool { audit("The browser was refused \(p["host"].str)\(p["port"].bool ? ":\(p["port"].str)" : "")", p["reason"].isNull ? p : p["reason"], cls: "bad") }
        case "cred.refresh":
            if p["ok"].bool { audit("Refreshed \(p["class"].str) at \(p["endpoint"].str)", p) } else { audit("Could not refresh \(p["class"].str) at \(p["endpoint"].str)", p["error"].isNull ? p : p["error"], cls: "bad") }
        case "doc.upload":
            if p["ok"].bool { audit("Sent \(p["path"].str) to \(p["host"].str)", p["url"].isNull ? p : p["url"]) } else if p["sent"].bool { audit("Sent \(p["path"].str) to \(p["host"].str), which refused it", p["error"].isNull ? p : p["error"], cls: "bad") } else { audit("Did not send \(p["path"].str) to \(p["host"].str)", p["error"].isNull ? p : p["error"], cls: "bad") }
        case "setting.change":
            let name = p["key"].str == "docs.google_upload" ? "Uploads to Google Docs" : p["key"].str
            let value = ["ask": "allow by hand", "allow": "always allow", "deny": "deny"][p["value"].str] ?? p["value"].str
            if p["state"].str == "applied" { audit("\(name): \(value), saved in config.toml", p) } else { audit("\(name): \(value) was not saved", p["error"].isNull ? p : p["error"], cls: "bad") }
        case "worktree.create", "worktree.restore", "worktree.remove":
            let commit = String(p["base_commit"].str.prefix(7))
            let from = p["base"].str.isEmpty ? "commit \(commit)" : "\(p["base"].str) at \(commit)"
            let left = p["uncommitted"].int.map { $0 > 0 ? " \($0) uncommitted file\($0 == 1 ? " is" : "s are") in the repository but not here." : "" } ?? ""
            if kind == "worktree.create" { audit("Working in a git worktree of its own, on \(p["branch"].str), from \(from).\(left)", p["path"], outside: !left.isEmpty) } else if kind == "worktree.restore" { audit("Made its worktree again, on \(p["branch"].str)", p["path"]) } else { audit("Removed its worktree and \(p["branch"].str): nothing in them was unlanded", p["path"]) }
        case "approval.change":
            if p["kind"].str == "all" { audit(p["off"].bool ? "Don't ask: off, writes and commands ask again" : "Don't ask: on, writes and commands approved without asking", p, cls: p["off"].bool ? "" : "warn") } else { audit(auditLabels[kind]!, p) }
        case "context.fold":
            if !narrowed.isEmpty { narrowed.removeLast() }
            audit(auditLabels[kind]!, p)
        case "context.widen":
            narrowed = []
            audit(auditLabels[kind]!, p)
        default:
            if let label = auditLabels[kind] { audit(label, p) }
        }
        paintActivity()
    }

    private func asideAgent() -> String? {
        guard let name = narrowed.last, !name.isEmpty else { return nil }
        return name.prefix(1).uppercased() + name.dropFirst()
    }

    private func marksLabel(_ marks: [JSON]) -> String {
        var said: [(of: String, state: String, steps: [String])] = []
        for m in marks {
            if let i = said.firstIndex(where: { $0.of == m["of"].str && $0.state == m["state"].str }) { said[i].steps.append(m["step"].str) } else { said.append((m["of"].str, m["state"].str, [m["step"].str])) }
        }
        return said.map { "Step\($0.steps.count == 1 ? "" : "s") \($0.steps.joined(separator: ", ")) of \($0.of) marked \($0.state)" }.joined(separator: " · ")
    }

    private func llmResp(_ p: JSON) {
        streamText?.remove()
        streamFold?.remove()
        streamThinking?.remove()
        streamText = nil
        streamFold = nil
        streamThinking = nil
        let t = agent()
        let previousFold = fold
        let content = p["content"].str
        let aside = !content.isEmpty && asideAgent() != nil ? content : ""
        // A run's last line for the harness is not for the person, who reads
        // that the run finished.
        let said = aside.isEmpty ? content.replacingOccurrences(of: #"\n?NODWYN_RUN_COMPLETE\s*$"#, with: "", options: .regularExpression) : ""
        if !said.isEmpty { fold = nil }
        thought = nil
        let thinkingText = p["thinking"].str
        if !thinkingText.isEmpty {
            let node = TNode(.thinking, label: "Thinking", text: thinkingText)
            node.what = thinkingText.trimmingCharacters(in: .whitespacesAndNewlines).components(separatedBy: "\n").first ?? ""
            let first = p["tool_calls"][0]["name"].str
            let writing = category(first) == "write" && writeGroup != nil && said.isEmpty
            if writing { absorb() }
            let open: TNode? = category(first) == "command" ? commandGroup?.el : writing ? writeGroup?.el : group?.el
            if !said.isEmpty { t.append(node) } else if let open { open.append(node) } else {
                activity(node)
                thought = node
            }
        }
        if !aside.isEmpty {
            let lines = aside.trimmingCharacters(in: .whitespacesAndNewlines).components(separatedBy: "\n").count
            let scheme = aside.range(of: #"^\s*(```[\w-]*\s*)?\("#, options: .regularExpression) != nil
            let n = audit("\(asideAgent()!) replied\(scheme ? " in Scheme" : "") · \(lines) \(lines == 1 ? "line" : "lines")", .string(aside), cls: "aside")
            n.mono = "pre"
        }
        if !said.isEmpty {
            t.append(TNode(.prose, text: said))
            group = nil
            marks = nil
            commandGroup = nil
            if !brief(content) { writeGroup = nil }
        }
        let u = p["usage"]
        if !u.isNull {
            if usage == nil { tokens = Tokens() }
            tokens.input += u["prompt_tokens"].double ?? 0
            tokens.output += u["output_tokens"].double ?? 0
            tokens.requests += 1
            if u["unreported"].bool { tokens.unreported += 1 }
            tokens.largest = max(tokens.largest, u["prompt_tokens"].double ?? 0)
            tokens.reasoning += u["reasoning_tokens"].double ?? 0
            tokens.ms += u["total_ms"].double ?? 0
            if !u["unreported"].bool { tokens.wall += u["wall_ms"].double ?? 0 }
            let prompt = u["prompt_tokens"].double ?? 0
            if !u["unreported"].bool && prompt > 0 {
                if let c = u["cached_tokens"].double {
                    tokens.cachedIn += prompt
                    tokens.cached += c
                } else if let c = u["estimated_cached_tokens"].double {
                    tokens.estCachedIn += prompt
                    tokens.estCached += c
                }
            }
            if let c = u["cost"].double {
                tokens.cost += c
                tokens.priced += 1
                tokens.estimated = tokens.estimated || u["cost_estimated"].bool
            } else { tokens.unpriced += 1 }
            if usage == nil { usage = TNode(.usage) }
            let body = fold ?? usage?.parent ?? previousFold ?? activity()
            body.append(usage!)
            let tk = tokens
            let time = tk.ms > 0 ? String(format: " · %.1f s with the model", tk.ms / 1000) : ""
            let speed = tk.wall > 0 && tk.output > 0 ? String(format: " · %.1f tok/s", tk.output / (tk.wall / 1000)) : ""
            let cache = tk.cachedIn > 0 ? " · \(Int((100 * tk.cached / tk.cachedIn).rounded()))% cached" : tk.estCachedIn > 0 ? " · ≈\(Int((100 * tk.estCached / tk.estCachedIn).rounded()))% cached" : ""
            let cost = tk.priced > 0 ? " · \(tk.unpriced > 0 ? "at least " : "")\(usd(tk.cost, estimated: tk.estimated))" : ""
            let reasoning = tk.reasoning > 0 ? " (\(Int(tk.reasoning).formatted()) reasoning)" : ""
            let over = tk.requests > 1 ? " over \(tk.requests) requests · largest prompt \(Int(tk.largest).formatted())" : ""
            let silent = tk.unreported > 0 ? " · \(tk.unreported == tk.requests ? "the server reported no tokens" : "\(tk.unreported) of them reported no tokens")" : ""
            usage!.text = tk.unreported == tk.requests ? "tokens not reported\(cost)\(time)" : "\(Int(tk.input).formatted()) → \(Int(tk.output).formatted()) tokens\(reasoning)\(over)\(silent)\(cache)\(cost)\(speed)\(time)"
        }
        call = nil
        openCalls = [:]
    }

    private func toolCall(_ p: JSON) {
        let name = p["name"].str
        let kind = category(name)
        let summary = callSummary(name, p["args"])
        let argsText = p["args"].pretty
        if kind == "write" {
            group = nil
            marks = nil
            commandGroup = nil
            if writeGroup != nil { absorb() } else {
                let el = TNode(.group, label: "Edited")
                el.icon = "pencil"
                activity(el)
                if let th = thought { el.append(th) }
                thought = nil
                writeGroup = (el, fold, [], 0)
            }
            let a = argsObject(p["args"])
            let file = a["path"].string ?? a["target"].string ?? summary
            if !file.isEmpty, !writeGroup!.files.contains(file) { writeGroup!.files.append(file) }
            paintWrites()
            let verb = ["fs-edit": "Edit", "doc-export": "Export"][name] ?? "Write"
            let step = TNode(.step, label: verb)
            step.icon = "doc"
            step.mono = file
            step.result = "running…"
            step.detail = argsText
            writeGroup!.el.append(step)
            let c = Call(id: p["id"].str, name: name, kind: kind, node: step, fold: fold)
            c.inWriteGroup = true
            call = c
            return
        }
        if kind == "read" {
            commandGroup = nil
            writeGroup = nil
            marks = nil
            if group == nil {
                let el = TNode(.group, label: isMCP(name) ? "Gathered" : "Looked around")
                el.icon = "eye"
                activity(el)
                if let th = thought { el.append(th) }
                thought = nil
                group = (el, [:], [], [])
            }
            group!.counts[lookKind(name), default: 0] += 1
            if !group!.tools.contains(toolLabel(name)) { group!.tools.append(toolLabel(name)) }
            if isMCP(name) {
                group!.servers.insert(String(name.components(separatedBy: "__")[0]))
                group!.el.label = "Gathered"
            }
            let g = group!
            g.el.what = g.servers.isEmpty ? describe(g.counts) : "\(g.servers.count) server\(g.servers.count == 1 ? "" : "s") · \(describe(g.counts))"
            g.el.names = g.tools.prefix(3).joined(separator: " · ")
            let row = TNode(.call, label: toolLabel(name))
            row.mono = summary
            row.result = "…"
            row.detail = "Arguments\n\(argsText)"
            g.el.append(row)
            call = Call(id: p["id"].str, name: name, kind: kind, node: row, fold: fold)
            return
        }
        if kind == "command" {
            group = nil
            writeGroup = nil
            marks = nil
            if commandGroup == nil {
                let el = TNode(.group)
                el.icon = "terminal"
                activity(el)
                if let th = thought { el.append(th) }
                thought = nil
                commandGroup = CommandGroup(el: el, fold: fold)
            }
            let g = commandGroup!
            let line = commandLine(p["args"])
            let row = TNode(.call, label: line.isEmpty ? summary : line)
            row.result = "running…"
            row.detail = "Arguments\n\(argsText)"
            g.el.append(row)
            g.startedAt = Date()
            g.waiting = false
            paintCommands(g)
            let c = Call(id: p["id"].str, name: name, kind: kind, node: row, fold: fold)
            c.commandGroup = g
            c.command = line.isEmpty ? summary : line
            call = c
            paintActivity()
            return
        }
        group = nil
        writeGroup = nil
        marks = nil
        commandGroup = nil
        thought = nil
        let step = TNode(.step)
        step.icon = isMCP(name) ? "plug" : "terminal"
        step.mono = (isMCP(name) ? "\(toolLabel(name)) \(summary)" : "\(name) \(summary)").trimmingCharacters(in: .whitespaces)
        step.result = "running…"
        step.detail = argsText
        activity(step)
        let c = Call(id: p["id"].str, name: name, kind: kind, node: step, fold: fold)
        if name == "shell-start" { c.command = commandLine(p["args"]) }
        call = c
        paintActivity()
    }

    private func paintWrites() {
        guard let g = writeGroup else { return }
        g.el.what = [g.files.count == 1 ? "1 file" : "\(g.files.count) files", g.failed > 0 ? "\(g.failed) failed" : ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func paintCommands(_ g: CommandGroup) {
        let ran = { (n: Int) in "Ran \(n) \(n == 1 ? "command" : "commands")" }
        let failed = g.failed > 0 ? "\(g.failed) failed" : ""
        if g.waiting {
            g.el.label = g.done > 0 ? "\(ran(g.done)), waiting for your answer" : "Waiting for your answer"
            g.el.what = failed
        } else if g.startedAt != nil {
            g.el.label = g.done > 0 ? "\(ran(g.done)), running another" : "Running a command"
            g.el.what = failed
        } else {
            g.el.label = ran(g.done)
            g.el.what = ["in \(spanWords(g.ms))", failed].filter { !$0.isEmpty }.joined(separator: " · ")
        }
        paintActivity(g.fold)
    }

    // waiting marks the call in progress as stopped at a question, or not.
    func waiting(_ on: Bool) {
        guard let c = call else { return }
        guard c.waiting != on else { return }
        c.waiting = on
        paintActivity(c.fold)
        if let g = c.commandGroup {
            g.waiting = on
            c.node.result = on ? "waiting for your answer" : "running…"
            paintCommands(g)
        } else if c.node.cls.isEmpty, c.kind != "read" {
            c.node.result = on ? "waiting for your answer" : "running…"
        }
        publish()
    }

    private func decision(_ p: JSON) {
        var batch: Call?
        if openCalls.count > 1 { batch = openCalls.values.first { $0.name == p["prim"].str && !$0.judged } }
        batch?.judged = true
        let c = batch ?? call
        var text = ""
        let d = p["decision"].str, actor = p["actor"].str, answer = p["answer"].str, scope = p["scope"].str
        if d == "deny" { text = "denied" } else if p["checker"].str == "standing" { text = p["reason"].str.contains("approval.writes") ? "went ahead: a write in the folder" : "standing approval" } else if d == "confirm" && actor == "judge" { text = answer == "yes" ? "the judge allowed" : "the judge refused" } else if d == "confirm" && actor == "unattended" { text = answer == "yes" ? "went ahead: nobody to ask" : "declined: nobody to ask" } else if d == "confirm" && scope == "all" { text = "allowed: don't ask" } else if d == "confirm" && actor == "setting" { text = "allowed by Settings › General › Approvals" } else if d == "confirm" { text = answer == "yes" ? (!scope.isEmpty && scope != "once" ? "you allowed · \(scope)" : "you allowed once") : answer == "turn" ? "allowed for this turn" : "you denied" }
        if let c, p["origin"].str == "model", indexing.contains(c.name), p["prim"].str != c.name, !(d == "confirm" && actor != "not asked") { return }
        guard let c, p["origin"].str == "model" else {
            if d != "allow" || p["checker"].bool { audit("Guard: \(p["prim"].str) \(d)\(p["reason"].str.isEmpty ? "" : " · \(p["reason"].str)")", p, cls: d == "deny" ? "bad" : "") }
            return
        }
        let prim = p["prim"].str
        if (prim == "shell-exec" || prim == "shell-start") && !p["args"].str.isEmpty && c.kind != "command" {
            c.command = "\(prim) \(p["args"].str)"
            if c.kind == "read" { c.node.mono = c.command } else { c.node.names = c.command }
            paintActivity(c.fold)
        }
        if text.isEmpty { return }
        if c.node.kind == .step {
            c.node.note = text
            if d == "deny" { c.node.cls = "failed" }
        } else { c.decision = text }
    }

    private func toolResult(_ p: JSON) {
        let id = p["id"].str, name = p["name"].str
        guard let c = openCalls[id] ?? call, c.id == id, c.name == name else {
            if name == "plan-step" && p["ok"].bool && p["value"].str.range(of: #"^Step \d+ is "#, options: .regularExpression) != nil { return }
            if name == "plan-write" && p["ok"].bool && p["value"].str.hasPrefix("Plan recorded: ") { return }
            if !p["ok"].bool && p["error"].str.hasPrefix("Not executed: ") { skip(name, String(p["error"].str.dropFirst("Not executed: ".count))) } else { audit("\(toolLabel(name)) \(p["ok"].bool ? "returned" : "failed")", p["ok"].bool ? p["value"] : p["error"], cls: p["ok"].bool ? "" : "bad") }
            return
        }
        let ok = p["ok"].bool
        let body = ok ? p["value"].str : p["error"].str
        let ms: String = p["ms"].double.map { $0 >= 1000 ? String(format: "%.1f s", $0 / 1000) : "\(Int($0)) ms" } ?? ""
        if c.kind == "read" {
            c.node.cls = ok ? "ok" : "failed"
            c.node.result = [ok ? sizeOf(body.utf8.count) : "failed", ms, c.decision].filter { !$0.isEmpty }.joined(separator: " · ")
            c.node.detail += "\n\n\(ok ? "Result" : "Error")\n\(body)"
            if !ok, var g = group, g.el === c.node.parent {
                g.counts["failed", default: 0] += 1
                g.el.what = describe(g.counts)
                group = g
            }
        } else if let g = c.commandGroup {
            let status = ok ? exitStatus(body) : nil
            let failed = !ok || (status != nil && status != 0)
            g.done += 1
            if failed { g.failed += 1 }
            g.ms += p["ms"].double ?? (g.startedAt.map { Date().timeIntervalSince($0) * 1000 } ?? 0)
            g.startedAt = nil
            g.waiting = false
            c.node.result = [!ok ? "failed" : status.map { "exit \($0)" } ?? "done", ms, c.decision].filter { !$0.isEmpty }.joined(separator: " · ")
            c.node.cls = failed ? "failed" : "ok"
            c.node.detail += "\n\n\(ok ? "Result" : "Error")\n\(body)"
            if failed {
                c.node.open = true
                g.el.open = true
            }
            paintCommands(g)
        } else {
            let status = ok ? exitStatus(body) : nil
            if !ok {
                c.node.cls = "failed"
                c.node.result = "failed"
            } else if let status {
                c.node.cls = status == 0 ? "ok" : "failed"
                c.node.result = "exit \(status)"
            } else {
                c.node.cls = "ok"
                c.node.result = c.kind == "write" ? "written" : "done"
            }
            c.node.note = [ms, c.node.note].filter { !$0.isEmpty }.joined(separator: " · ")
            c.node.detail += "\n\n\(body)"
            if !ok {
                c.node.open = true
                if c.inWriteGroup, writeGroup != nil, writeGroup!.el === c.node.parent {
                    writeGroup!.failed += 1
                    paintWrites()
                    writeGroup!.el.open = true
                } else if let parent = c.node.parent, parent.kind == .group {
                    parent.open = true
                }
            }
        }
        openCalls[id] = nil
        if call === c { call = nil }
        paintActivity(c.fold)
    }
}

// limitsText is a task's limits in a line, as the conversation records
// them (limits.js): "tool calls 40, time 1h a turn; spend $2.00 for the task".
func limitsText(_ l: JSON) -> String {
    let kinds: [(String, String)] = [("tool_calls", "tool calls"), ("actions", "writes and commands"), ("tokens", "tokens"), ("wall_ns", "time")]
    var turn: [String] = []
    for (key, label) in kinds {
        guard let v = l[key].double, v > 0 else { continue }
        if key == "wall_ns" {
            let s = Int((v / 1e9).rounded())
            let (h, m, sec) = (s / 3600, (s % 3600) / 60, s % 60)
            turn.append("\(label) \([h > 0 ? "\(h)h" : "", m > 0 ? "\(m)m" : "", sec > 0 || s == 0 ? "\(sec)s" : ""].filter { !$0.isEmpty }.joined(separator: " "))")
        } else {
            turn.append("\(label) \(Int(v).formatted())")
        }
    }
    var parts = turn.isEmpty ? [] : ["\(turn.joined(separator: ", ")) a turn"]
    if let c = l["cost"].double, c > 0 { parts.append(String(format: "spend $%.2f for the task", c)) }
    return parts.isEmpty ? "none" : parts.joined(separator: "; ")
}
