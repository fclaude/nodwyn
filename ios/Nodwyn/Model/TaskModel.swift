import Foundation

// TaskModel is one task's page, as task.js is the console's: it subscribes
// to the session (or reads a closed one's log), draws its events through a
// Transcript, keeps the questions it waits on, and sends what the person
// says. It follows protocol.md's order for catching up: subscribe, read the
// rest of the fixed prefix, then draw what arrived live meanwhile.
@MainActor
@Observable
final class TaskModel {
    let id: String
    let desk: Desk
    var conn: Connection { desk.conn }
    let transcript = Transcript()

    private(set) var loading = true
    private(set) var failed: String?
    private(set) var busy = false
    private(set) var statusDetail = ""
    private(set) var prompts: [JSON] = [] // waiting questions, oldest first
    private(set) var info: JSON = .null
    private(set) var totals: JSON = .null
    private(set) var plan: (steps: [String], marks: [Int: JSON])?
    private(set) var earlier = false
    // held is the daemon's queue: the messages waiting behind the running
    // turn, the next first, whichever client queued them (takeQueue).
    private(set) var held: [String] = []
    @ObservationIgnored private var queueRevision: Double = 0
    private(set) var context: (est: Double, high: Double) = (0, 0)
    var acting = false
    var notice: String?
    // review is the comments written on the worktree's changes and not yet
    // sent; it outlives the changes sheet, as the console's drafts do.
    var review = Review()
    // attachments are the files chosen for the next message; uploading is
    // true while they go, when the composer waits and a question an image
    // asks can still be answered.
    var attachments: [Attachment] = []
    private(set) var uploading = false

    @ObservationIgnored private var resolved: Set<String> = []
    @ObservationIgnored private var seen: Set<Int> = []
    @ObservationIgnored private var queued: [JSON] = []
    @ObservationIgnored private var subscribed = false
    @ObservationIgnored private var listener: UUID?
    @ObservationIgnored private var version = 0
    @ObservationIgnored private var totalsTask: Task<Void, Never>?
    @ObservationIgnored private var streamTask: Task<Void, Never>?
    @ObservationIgnored private var streams: [(kind: String, text: String)] = []
    @ObservationIgnored private var historyCursor = 0
    @ObservationIgnored private var historyThrough = 0
    @ObservationIgnored private var gaugeFrames: [(agent: String, est: Double, reported: Double)] = []
    @ObservationIgnored private var gaugeConversation: (est: Double, reported: Double) = (0, 0)
    @ObservationIgnored private var gaugeFollowed: Int? // -1 the conversation, else a frame
    // The latest turn's clock, as the console's monitor reads it: from its
    // message to its turn.end, or to now while it runs.
    private(set) var turnStart: Date?
    private(set) var turnEnd: Date?
    private(set) var lastAt: Date?

    init(id: String, desk: Desk) {
        self.id = id
        self.desk = desk
    }

    var session: Session? { desk.sessions[id] }
    var open: Bool { session?.open ?? false }
    var activePrompt: JSON? { prompts.first { !resolved.contains($0["payload"]["ID"].str) } }

    func start() {
        if listener == nil {
            listener = conn.onEvent { [weak self] method, params in self?.frame(method, params) }
        }
        Task { await load() }
    }

    func stop() {
        if let listener { conn.removeListener(listener) }
        listener = nil
        if subscribed { Task { [conn, id] in _ = try? await conn.call("session.unsubscribe", ["id": .string(id)]) } }
        subscribed = false
        // A restart must not mistake a cancelled stream flush for one still pending.
        totalsTask?.cancel()
        totalsTask = nil
        streamTask?.cancel()
        streamTask = nil
    }

    func load() async {
        version += 1
        let mine = version
        loading = true
        failed = nil
        subscribed = false
        seen = []
        shownEvents = []
        queued = []
        resolved = []
        prompts = []
        plan = nil
        streams = []
        held = []
        queueRevision = 0
        gaugeFrames = []
        gaugeConversation = (0, 0)
        gaugeFollowed = nil
        context = (0, 0)
        turnStart = nil
        turnEnd = nil
        lastAt = nil
        transcript.reset()
        if desk.sessions[id] == nil { await desk.refresh() }
        guard mine == version, let item = desk.sessions[id] else {
            loading = false
            failed = "No such task. It may have been started by a daemon that is no longer running."
            return
        }
        busy = item.busy
        do {
            var page: JSON
            var pending: [JSON] = []
            let latest: JSON = conn.has("log.runs") ? true : false
            if item.open {
                let snapshot = try await conn.call("session.subscribe", ["id": .string(id), "after": 0, "limit": 500, "latest_run": latest])
                guard mine == version else { return }
                subscribed = true
                page = snapshot["page"]
                pending = snapshot["pending"].array
                busy = snapshot["busy"].bool
                // An older daemon has no queue to say: the list is then this
                // app's own.
                if !snapshot["queue"].isNull { takeQueue(snapshot["queue"]) }
            } else {
                page = try await conn.call("log.read", ["id": .string(id), "after": 0, "limit": 500, "latest_run": latest])
            }
            guard mine == version else { return }
            historyCursor = page["run"]["seq"].int ?? 0
            historyThrough = page["through"].int ?? 0
            earlier = page["earlier"].bool
            for event in page["context"].array {
                if let s = event["seq"].int { seen.insert(s) }
                gauge(event)
            }
            let through = page["through"]
            while true {
                guard mine == version else { return }
                for event in page["events"].array { render(event, live: false) }
                if !page["more"].bool { break }
                page = try await conn.call("log.read", ["id": .string(id), "after": page["next"], "through": through, "limit": 500])
            }
            guard mine == version else { return }
            loading = false
            for event in pending { render(event, live: false) }
            for event in queued { render(event, live: true) }
            queued = []
            transcript.waiting(activePrompt != nil)
            transcript.publish()
            transcript.showLatest()
            if item.open { await loadInfo() }
            await loadTotals()
        } catch {
            guard mine == version else { return }
            loading = false
            failed = "Could not read the conversation: \(error.localizedDescription)"
        }
    }

    // loadEarlier reads the runs before the one shown, whole (a phone shows
    // fewer runs than the console's five-at-a-time list, and has the room
    // for one at a time).
    func loadEarlier() async {
        guard earlier, conn.has("log.runs"), historyCursor > 0 else { return }
        do {
            let runs = try await conn.call("log.runs", ["id": .string(id), "before": .number(Double(historyCursor)), "through": .number(Double(historyThrough)), "limit": 1])
            guard let run = runs["runs"].array.first else {
                earlier = false
                return
            }
            var events: [JSON] = []
            var page = try await conn.call("log.read", ["id": .string(id), "after": .number(Double((run["seq"].int ?? 1) - 1)), "through": run["through"], "limit": 500])
            while true {
                events += page["events"].array
                if !page["more"].bool { break }
                page = try await conn.call("log.read", ["id": .string(id), "after": page["next"], "through": run["through"], "limit": 500])
            }
            historyCursor = run["seq"].int ?? 0
            earlier = runs["more"].bool
            // The earlier run is drawn ahead of what is shown, as the
            // console draws it, by drawing everything again in order.
            let shown = shownEvents
            let drawn = transcript.shown.count
            transcript.reset()
            plan = nil
            seen = []
            shownEvents = []
            for e in events + shown { render(e, live: false) }
            transcript.waiting(activePrompt != nil)
            transcript.publish()
            transcript.showLatest(keep: drawn)
        } catch {
            notice = "Could not read the earlier runs: \(error.localizedDescription)"
        }
    }

    @ObservationIgnored private var shownEvents: [JSON] = []

    func loadInfo() async {
        guard conn.has("session.info"), let i = try? await conn.call("session.info", ["id": .string(id)]) else { return }
        info = i
    }

    func loadTotals() async {
        guard conn.has("session.totals"), let t = try? await conn.call("session.totals", ["id": .string(id)]) else { return }
        totals = t
    }

    private func scheduleTotals() {
        totalsTask?.cancel()
        totalsTask = Task {
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            await loadTotals()
        }
    }

    func frame(_ method: String, _ params: JSON) {
        guard params["id"].str == id else { return }
        if method == "session.closed" || (method == "session.event" && params["kind"].str == "session.closed") {
            flushStreams()
            subscribed = false
            busy = false
            prompts = []
            held = []
            notice = "This task was closed. Its conversation is kept."
            Task { await desk.refresh() }
            return
        }
        guard method == "session.event", params["kind"].str != "session.state" else { return }
        if loading {
            queued.append(params)
            return
        }
        let kind = params["kind"].str
        if kind == "stream.text" || kind == "stream.thinking" {
            // Fragments are joined before they are drawn, so a reply is not
            // laid out again for every token.
            let text = params["payload"].first("Text", "text").str
            if let last = streams.last, last.kind == kind { streams[streams.count - 1].text += text } else { streams.append((kind, text)) }
            if streamTask == nil {
                streamTask = Task {
                    try? await Task.sleep(for: .milliseconds(80))
                    // A flush meanwhile cancelled this task; try? swallowed
                    // the CancellationError, so without the guard the body
                    // still ran and flushed the next task's fragments early.
                    guard !Task.isCancelled else { return }
                    self.flushStreams()
                }
            }
            return
        }
        flushStreams()
        render(params, live: true)
        transcript.waiting(activePrompt != nil)
        transcript.publish()
    }

    private func flushStreams() {
        streamTask?.cancel()
        streamTask = nil
        guard !streams.isEmpty else { return }
        for s in streams { transcript.draw(["kind": .string(s.kind), "payload": ["Text": .string(s.text)]]) }
        streams = []
        transcript.publish()
    }

    private func render(_ event: JSON, live: Bool) {
        if let seq = event["seq"].int, seq > 0 {
            if seen.contains(seq) { return }
            seen.insert(seq)
            shownEvents.append(event)
            if live { scheduleTotals() }
        }
        let p = event["payload"]
        let kind = event["kind"].str
        gauge(event)
        if let seq = event["seq"].int, seq > 0 {
            // Live notifications carry no time; their arrival stands in.
            let at = parseTime(event["ts"].str) ?? Date()
            lastAt = at
            if kind == "user.msg" || kind == "eval.req" {
                turnStart = at
                turnEnd = nil
            } else if kind == "turn.end", turnStart != nil {
                turnEnd = at
            }
        }
        if !p["prompt_id"].str.isEmpty, ["guard.decision", "turn.checkpoint", "cred.register", "run.checkpoint", "setting.change"].contains(kind) { resolve(p["prompt_id"].str) }
        if live, ["approval.change", "schedule.run", "session.schedule", "session.model", "session.judge", "session.limits"].contains(kind), open { Task { await loadInfo() } }
        if live, kind == "session.title" { Task { await desk.refresh() } }
        switch kind {
        case "prompt.confirm", "prompt.secret", "prompt.choice":
            let pid = p["ID"].str
            if !resolved.contains(pid), !prompts.contains(where: { $0["payload"]["ID"].str == pid }) { prompts.append(event) }
        case "status":
            let state = p.first("State", "state").str
            if state == "idle" {
                busy = false
                // Idle does not say the queue is empty: the daemon announces
                // every queue change, including each start and a Stop's
                // discard, and those events alone govern held. Clearing it
                // here would drop messages still waiting whenever an idle
                // report arrived between turns, with no queue event to
                // restore them.
                transcript.draw(["kind": "turn.end", "payload": [:]])
                for e in prompts { resolved.insert(e["payload"]["ID"].str) }
                prompts = []
                if live, open { Task { await loadInfo() } }
            } else { busy = true }
            statusDetail = p.first("Detail", "detail").str
        case "user.msg", "eval.req":
            if !loading { busy = true }
            if kind == "user.msg", let i = held.firstIndex(of: p["text"].str) { held.remove(at: i) }
            transcript.draw(event)
        case "prompt.closed":
            resolve(p["ID"].str)
        case "queue":
            takeQueue(p)
        case "policy.result":
            operations.result(p)
        case "run.state", "run.turn":
            // The heading and the reply box follow the list's word on a run,
            // started or ended here or on another screen.
            if !loading { Task { await desk.refresh() } }
            transcript.draw(event)
        case "gate.plan":
            let steps = planSteps(p["plan"].str)
            var marks: [Int: JSON] = [:]
            for m in p["marks"].array { if let s = m["step"].int { marks[s] = m } }
            plan = steps.isEmpty ? nil : (steps, marks)
            transcript.draw(event)
        case "plan.step":
            if plan != nil, let s = p["step"].int { plan!.marks[s] = p }
            transcript.draw(event)
        default:
            transcript.draw(event)
        }
    }

    // gauge follows how big the context the model holds is (transcript.js,
    // contextGauge), as events arrive.
    private func gauge(_ e: JSON) {
        let p = e["payload"]
        switch e["kind"].str {
        case "session.start", "session.resume", "session.model":
            if let h = p["context"]["high_water"].double, h > 0 { context.high = h }
        case "user.msg", "context.widen": gaugeFrames = []
        case "context.narrow": if !p["lasting"].bool { gaugeFrames.append((p["agent"].string ?? "narrowed", 0, 0)) }
        case "context.fold": if !gaugeFrames.isEmpty { gaugeFrames.removeLast() }
        case "llm.req":
            if !p["endpoint"].str.isEmpty { gaugeFollowed = nil } else if gaugeFrames.isEmpty {
                gaugeFollowed = -1
                gaugeConversation = (p["est_tokens"].double ?? 0, 0)
            } else {
                gaugeFollowed = gaugeFrames.count - 1
                gaugeFrames[gaugeFrames.count - 1].est = p["est_tokens"].double ?? 0
            }
        case "llm.resp":
            let r = p["usage"]["prompt_tokens"].double ?? 0
            if gaugeFollowed == -1 { gaugeConversation.reported = r } else if let i = gaugeFollowed, i < gaugeFrames.count { gaugeFrames[i].reported = r }
            gaugeFollowed = nil
        case "context.compact":
            if p["compacted"].bool { gaugeConversation = (p["after_tokens"].double ?? 0, 0) }
        default: return
        }
        let est = (gaugeFrames.last?.est ?? 0) > 0 ? gaugeFrames.last!.est : gaugeConversation.est
        context.est = est
    }

    // takeQueue shows the daemon's queue. A snapshot and an event can arrive
    // in either order, so the highest revision wins.
    private func takeQueue(_ queue: JSON) {
        let revision = queue["revision"].double ?? 0
        guard revision >= queueRevision else { return }
        queueRevision = revision
        held = queue["messages"].array.compactMap(\.string)
    }

    private func resolve(_ pid: String) {
        resolved.insert(pid)
        prompts.removeAll { $0["payload"]["ID"].str == pid }
    }

    // answer replies to a waiting question with one of the methods its
    // card offers.
    func answer(_ prompt: JSON, method: String, params: JSON = [:]) async {
        guard !acting else { return }
        acting = true
        defer { acting = false }
        let pid = prompt["payload"]["ID"].str
        var all = params.object
        all["id"] = .string(id)
        all["prompt_id"] = .string(pid)
        do {
            _ = try await conn.call(method, .object(all))
            resolve(pid)
            transcript.waiting(activePrompt != nil)
        } catch {
            notice = "\(error.localizedDescription) Nothing was retried; check the conversation before answering again."
            if conn.live { await load() }
        }
        await desk.refreshAttention()
    }

    // send says what was typed: to an idle task as a turn, to a working one
    // as a steer (Send) or queued for after (Queue), as the console's reply
    // box does. A closed task is resumed first. It returns whether the text
    // went, so the box empties only then. The text is the box's own state,
    // not this model's: a keystroke redraws the box, never the conversation.
    // With unattended, an idle task works on it turn after turn with nobody
    // answering (session.run).
    func send(_ draft: String, mode: String? = nil, unattended: Bool = false) async -> Bool {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, !acting, !uploading else { return false }
        acting = true
        defer { acting = false }
        var queuedHere = false
        do {
            if !open {
                _ = try await conn.call("session.resume", ["id": .string(id)])
                await desk.refresh()
                acting = false
                await load()
                acting = true
            }
            if !busy && !attachments.isEmpty {
                // Each file goes before the message, as the console sends
                // them; an image waits for its own confirm, answered on
                // this page, so the question card stays usable meanwhile.
                acting = false
                uploading = true
                defer {
                    uploading = false
                    acting = true
                }
                while let file = attachments.first {
                    _ = try await conn.upload(file, to: id)
                    attachments.removeFirst()
                }
            }
            var params: JSON = ["id": .string(id), "text": .string(draft)]
            // The task works from here on, as the console has it. Said after
            // the call, it would undo the end of a turn that was over before
            // the call was answered, and the page would say "Working…" for
            // good.
            let idle = !busy
            busy = true
            if !idle {
                params = ["id": .string(id), "text": .string(draft), "mode": .string(mode ?? "steer")]
                held.append(draft)
                queuedHere = true
            }
            if unattended && idle {
                _ = try await conn.call("session.run", params)
                await desk.refresh()
            } else { _ = try await conn.call("session.send", params) }
            return true
        } catch {
            notice = "\(error.localizedDescription) Nothing was retried; check the conversation before sending again."
            if queuedHere, let i = held.lastIndex(of: draft) { held.remove(at: i) }
            if conn.live { await load() }
            return false
        }
    }

    // sendReview sends the review's comments as one message
    // (worktree.review) and clears them once the daemon took them; a
    // refusal keeps them. A run still going is refused, so it waits.
    func sendReview() async -> Bool {
        guard !review.isEmpty, !acting else { return false }
        acting = true
        defer { acting = false }
        do {
            _ = try await conn.call("worktree.review", review.params(id: id))
            review.clear()
            notice = "Review sent."
            return true
        } catch {
            notice = "Not sent: \(error.localizedDescription) Your comments are kept."
            return false
        }
    }

    // undoTurn puts the folder back as it was before the turn that began at
    // the message numbered turn (ADR 65), as the console's Undo does: the
    // daemon answers at once with an operation, whose policy.result says
    // how it went. It is refused during a turn.
    func undoTurn(_ turn: Int) async {
        guard open else {
            notice = "Resume the task to undo a turn."
            return
        }
        guard !acting else { return }
        acting = true
        defer { acting = false }
        do {
            let started = try await conn.call("session.undo_turn", ["id": .string(id), "turn": .number(Double(turn))])
            operations.expect(started["operation_id"].str) { [weak self] result in
                let err = result.first("Err", "err").str
                self?.notice = err.isEmpty ? "The folder is back as it was before that message." : "Not undone: \(err)"
            }
        } catch {
            notice = error.localizedDescription
        }
    }

    @ObservationIgnored private var operations = Operations()

    // attach chooses a file for the next message, unless it is too large
    // or already chosen.
    func attach(name: String, data: Data) {
        if let why = Attachment.refusal(name: name, bytes: data.count) {
            notice = why
            return
        }
        guard !attachments.contains(where: { $0.name == name && $0.data.count == data.count }) else { return }
        attachments.append(Attachment(name: name, data: data))
    }

    func abort() async {
        do { _ = try await conn.call("session.abort", ["id": .string(id)]) } catch { notice = error.localizedDescription }
    }

    // act runs one of the task's menu actions and reads the list again.
    func act(_ method: String, _ params: JSON = [:]) async -> Bool {
        var all = params.object
        all["id"] = .string(id)
        do {
            _ = try await conn.call(method, .object(all))
            await desk.refresh()
            return true
        } catch {
            notice = error.localizedDescription
            return false
        }
    }

    func resume() async {
        do {
            _ = try await conn.call("session.resume", ["id": .string(id)])
            await desk.refresh()
            await load()
        } catch { notice = "Could not resume this task: \(error.localizedDescription)" }
    }

    // What the stats row says, as the console's task panel does.
    var spend: String {
        guard !totals.isNull else { return "—" }
        let cost = totals["cost"].double ?? 0
        let unpriced = totals["unpriced"].int ?? 0
        if cost == 0 && unpriced > 0 { return "unpriced" }
        return (unpriced > 0 ? "at least " : "") + usd(cost, estimated: totals["estimated"].bool)
    }

    var turnTime: String {
        guard let start = turnStart else { return "—" }
        let until = turnEnd ?? (busy ? Date() : lastAt ?? start)
        let ms = max(0, until.timeIntervalSince(start) * 1000)
        let m = ms / 60000
        if m < 1 { return "\(Int((ms / 1000).rounded())) s" }
        if m < 90 { return "\(Int(m.rounded())) min" }
        return String(format: "%.1f h", m / 60)
    }

    var contextShare: String {
        guard context.high > 0, context.est > 0 else { return "—" }
        return "\(Int((100 * context.est / context.high).rounded()))%"
    }

    // status is what the header's pill says.
    var status: (text: String, kind: String) {
        if activePrompt != nil || (session?.needsAnswer ?? false) { return ("Waiting for you", "warn") }
        if let run = session?.run, !run.isNull { return ("\(run["unattended"].bool ? "Unattended run" : "Run") · turn \(run["turns"].int ?? 0)", "busy") }
        if busy { return (statusDetail.isEmpty ? "Working" : "Working · \(statusDetail)", "busy") }
        if !open { return ("Closed", "idle") }
        return ("Idle", "idle")
    }
}

// Operations matches a policy.result to the call that started it by its
// operation id. The result can arrive before the call returns, so whichever
// comes second runs the handler (task.js, expect).
struct Operations {
    private var handlers: [String: (JSON) -> Void] = [:]
    private var early: [String: JSON] = [:]

    mutating func expect(_ operation: String, _ handler: @escaping (JSON) -> Void) {
        guard !operation.isEmpty else { return }
        if let result = early.removeValue(forKey: operation) { handler(result) } else { handlers[operation] = handler }
    }

    mutating func result(_ p: JSON) {
        let operation = p.first("ID", "id").str
        guard !operation.isEmpty else { return }
        if let handler = handlers.removeValue(forKey: operation) { handler(p) } else { early[operation] = p }
    }
}
