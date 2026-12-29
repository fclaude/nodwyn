import Foundation

// A session in the task list: session.list's entry merged with the
// session.watch feed's state (protocol.md, "Watching session attention").
struct Session: Identifiable, Hashable {
    var id: String
    var raw: JSON
    var open: Bool
    var busy: Bool
    var needsAnswer: Bool

    // Home's classifications, as desk.js needsYou(), running() and recent().
    var needsYou: Bool { open && needsAnswer }
    var running: Bool { open && !needsAnswer && (busy || !run.isNull) }
    var recent: Bool { !archived && !(open && (needsAnswer || busy || !run.isNull)) }

    var repo: String { raw["repo"].str }
    var archived: Bool { raw["archived"].bool }
    var title: String {
        let t = raw["title"].str
        if !t.isEmpty { return t }
        let first = oneLine(raw["first_message"].str, 90)
        return first.isEmpty ? "Untitled task" : first
    }
    var lastEvent: Date? { parseTime(raw["last_event"].str) }
    var changes: [String] { raw["changes"].array.compactMap(\.string) }
    // changedWords counts the files the task changed. That there are none is
    // said only when the folder was compared (changed): the writes nodwyn
    // allowed say nothing of what a command did. Nil says neither.
    var changedWords: String? {
        let n = max(raw["changed"].int ?? 0, changes.count)
        if n == 0 { return raw["changed"].int == nil ? nil : "No files changed" }
        return "\(n) file\(n == 1 ? "" : "s") changed"
    }
    var worktree: JSON { raw["worktree"] }
    // project is the folder a task belongs to: its repository for a task in
    // a worktree of its own (ADR 34), else its folder.
    var project: String { worktree["repository"].string ?? repo }
    var branch: String { worktree["branch"].str }
    // run is the run that works on the task now, turn after turn
    // (ADR 18), or null.
    var run: JSON { raw["run"]["status"].str == "running" ? raw["run"] : .null }
}

// waitingTasks lists one card per flagged task, with its first event as
// home.js does, even before attention.list has that event. An absent event is
// nil, so the lists show a generic waiting card and offer no answer until the
// question itself is known.
func waitingTasks(_ sessions: [Session], pending: [String: [JSON]]) -> [(session: Session, event: JSON?)] {
    var out: [(session: Session, event: JSON?)] = []
    for session in sessions where session.needsYou {
        out.append((session, pending[session.id]?.first))
    }
    return out
}

// recentTasks is Home's Recently finished, with the console's limit of five.
func recentTasks(_ sessions: [Session]) -> [Session] {
    Array(sessions.filter { $0.recent }.prefix(5))
}

// Desk is what every screen reads, as desk.js is the page's: the task list,
// which tasks need an answer and what they ask, the folders, the settings
// the composer needs. It is refreshed from the daemon
// and updated by the content-free session.watch feed; it is never an
// authority for anything.
@MainActor
@Observable
final class Desk {
    let conn: Connection
    private(set) var sessions: [String: Session] = [:]
    private var states: [String: JSON] = [:]
    private(set) var pending: [String: [JSON]] = [:] // id -> waiting prompt events
    private(set) var firstSeen: [String: Date] = [:] // prompt id -> when this app first saw it
    private(set) var settings: JSON = .null
    private(set) var keychain: JSON = .null
    private(set) var workspaces: [JSON] = []
    private(set) var forgotten: Set<String> = []
    private(set) var lastFolder = ""
    private(set) var models: JSON = .null
    var error: String?
    private var version = 0
    private var listener: UUID?
    private var attentionTask: Task<Void, Never>?

    init(conn: Connection) {
        self.conn = conn
        listener = conn.onEvent { [weak self] method, params in
            guard let self, method == "session.event" else { return }
            switch params["kind"].str {
            case "session.state": self.watch(params["payload"])
            default: break
            }
        }
    }

    func reset() {
        sessions = [:]
        states = [:]
        pending = [:]
    }

    func start() async {
        // Revisions are daemon-local: a reconnect starts tracking afresh.
        states = [:]
        await refreshSetup()
        await refresh()
        if conn.has("session.watch"), let list = try? await conn.call("session.watch") {
            for state in list.array { watch(state, notify: false) }
        }
        Task { await refreshModels() }
    }

    func refresh() async {
        version += 1
        let mine = version
        do {
            let list = try await conn.call("session.list")
            guard mine == version else { return }
            var next: [String: Session] = [:]
            for item in list.array {
                let id = item["id"].str
                let state = states[id]
                next[id] = Session(id: id, raw: item, open: state?["open"].bool ?? item["open"].bool, busy: state?["busy"].bool ?? item["busy"].bool, needsAnswer: state?["needs_answer"].bool ?? false)
            }
            sessions = next
            await refreshAttention()
        } catch {
            report("Could not read the task list", error)
        }
    }

    func refreshAttention() async {
        guard conn.has("attention.list"), let items = try? await conn.call("attention.list") else { return }
        var next: [String: [JSON]] = [:]
        for item in items.array {
            let list = item["pending"].array
            next[item["id"].str] = list
            for ev in list {
                let pid = ev["payload"]["ID"].str
                if firstSeen[pid] == nil { firstSeen[pid] = Date() }
            }
        }
        pending = next
    }

    func refreshSetup() async {
        if conn.has("settings.read"), let s = try? await conn.call("settings.read") { settings = s }
        if conn.has("keychain.status"), let k = try? await conn.call("keychain.status") { keychain = k }
        if conn.has("workspace.active"), let a = try? await conn.call("workspace.active") { lastFolder = a["path"].str }
        await refreshWorkspaces()
    }

    // use takes the settings a write answered with, which are the daemon's
    // settings after it.
    func use(settings: JSON) {
        if !settings.isNull && !settings["values"].isNull { self.settings = settings }
    }

    func use(keychain: JSON) {
        if !keychain.isNull { self.keychain = keychain }
    }

    func refreshWorkspaces() async {
        if conn.has("workspace.list") { workspaces = (try? await conn.call("workspace.list"))?.array ?? [] }
        if conn.has("workspace.forgotten") { forgotten = Set((try? await conn.call("workspace.forgotten"))?.array.compactMap(\.string) ?? []) }
    }

    func refreshModels() async {
        guard conn.has("models.status") else { return }
        models = (try? await conn.call("models.status")) ?? .null
    }

    private func watch(_ state: JSON, notify: Bool = true) {
        let id = state["id"].str
        let previous = states[id]
        if let previous, (previous["revision"].double ?? 0) >= (state["revision"].double ?? 0) { return }
        states[id] = state
        guard var item = sessions[id] else {
            // A session opened by another client: fetch the list once.
            if state["open"].bool { Task { await refresh() } }
            return
        }
        item.open = state["open"].bool
        item.busy = state["busy"].bool
        item.needsAnswer = state["needs_answer"].bool
        sessions[id] = item
        // A turn that ended or a task that closed has new activity and
        // perhaps a title, so the list is read again.
        let untitled = item.raw["title"].str.isEmpty && item.raw["first_message"].str.isEmpty
        if notify, let previous, (previous["busy"].bool && !item.busy) || (previous["open"].bool && !item.open) || (untitled && item.open) {
            Task { await refresh() }
        } else if notify, previous == nil, untitled, item.open {
            Task { await refresh() }
        }
        if !item.open || !item.needsAnswer { pending[id] = nil }
        if (previous?["needs_answer"].bool ?? false) != item.needsAnswer || item.needsAnswer { scheduleAttention() }
    }

    private func scheduleAttention() {
        attentionTask?.cancel()
        attentionTask = Task {
            try? await Task.sleep(for: .milliseconds(150))
            guard !Task.isCancelled else { return }
            await refreshAttention()
        }
    }

    func report(_ what: String, _ error: Error) {
        if conn.live { self.error = "\(what): \(error.localizedDescription)" }
    }

    // Lists, newest activity first.
    var all: [Session] {
        sessions.values.sorted { ($0.lastEvent ?? .distantPast) > ($1.lastEvent ?? .distantPast) }
    }

    var active: [Session] { all.filter { !$0.archived } }

    var running: [Session] { all.filter { $0.running } }
    var recent: [Session] { recentTasks(all) }
    var needsYouSessions: [Session] { all.filter { $0.needsYou } }

    // waiting has one entry per task that needs you, with its first waiting
    // prompt, or a generic entry while attention.list has no event.
    var waiting: [(session: Session, event: JSON?)] { waitingTasks(all, pending: pending) }

    var needsYou: Int { needsYouSessions.count }

    // folders are where a new task may start: the workspaces the person
    // named, then the folders tasks used, newest first, less the ones
    // forgotten (ADR 22).
    var folders: [String] {
        var seen = Set<String>()
        var out: [String] = []
        for w in workspaces {
            let p = w["path"].str
            if !p.isEmpty, seen.insert(p).inserted { out.append(p) }
        }
        for s in all {
            let p = s.project
            if !p.isEmpty, !forgotten.contains(p), seen.insert(p).inserted { out.append(p) }
        }
        return out
    }

    func workspace(_ path: String) -> JSON? { workspaces.first { $0["path"].str == path } }

    func folderName(_ path: String) -> String {
        if let ws = workspace(path), !ws["name"].str.isEmpty { return ws["name"].str }
        let trimmed = path.hasSuffix("/") ? String(path.dropLast()) : path
        return trimmed.split(separator: "/").last.map(String.init) ?? (path.isEmpty ? "—" : path)
    }

    // defaultModel is what a new task starts on when nothing is chosen.
    var defaultModel: String {
        let choice = settings["choices"].array.first { $0["default"].bool }
        if let c = choice { return c["name"].str == "control" ? c["model"].str : c["name"].str }
        return settings["control"]["Model"].str
    }

    func forgetLocally(_ id: String) {
        sessions[id] = nil
        pending[id] = nil
    }
}

func parseTime(_ s: String) -> Date? {
    if s.isEmpty { return nil }
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    if let d = f.date(from: s) { return d }
    f.formatOptions = [.withInternetDateTime]
    return f.date(from: s)
}
