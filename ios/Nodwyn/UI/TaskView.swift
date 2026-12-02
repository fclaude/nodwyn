import SwiftUI

// TaskView is a task's page: its heading and state, the conversation with
// the question it waits on at its end, its plan, what it cost, and the
// reply box.
struct TaskView: View {
    @Environment(AppModel.self) private var app
    @Environment(Folds.self) private var folds
    let desk: Desk
    @State private var model: TaskModel
    @State private var renaming = false
    @State private var name = ""
    @State private var showChanges = false
    @State private var confirmDelete = false

    init(desk: Desk, id: String) {
        self.desk = desk
        _model = State(initialValue: TaskModel(id: id, desk: desk))
    }

    private var conn: Connection { desk.conn }

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 18) {
                    header
                    if let n = model.notice { Banner(text: n) { model.notice = nil } }
                    if model.earlier {
                        Button("Show the earlier run") { Task { await model.loadEarlier() } }.buttonStyle(PillButton())
                    }
                    if model.loading {
                        HStack(spacing: 8) { ProgressView(); Text("Loading the conversation…").font(Face.sans(15)).foregroundStyle(Ink.muted) }
                    } else if let f = model.failed {
                        VStack(alignment: .leading, spacing: 10) {
                            Text(f).font(Face.sans(15)).foregroundStyle(Ink.bad)
                            Button("Retry") { Task { await model.load() } }.buttonStyle(PillButton())
                        }
                    } else if model.transcript.empty {
                        Text(model.open ? "Nothing yet. Say what you want done." : "This task has no conversation.").font(Face.sans(15)).foregroundStyle(Ink.muted)
                    }
                    let version = model.transcript.version
                    ForEach(model.transcript.nodes) { node in TurnView(node: node, version: version) }
                    if let plan = model.plan { PlanCard(steps: plan.steps, marks: plan.marks) }
                    if !model.held.isEmpty {
                        ForEach(Array(model.held.enumerated()), id: \.offset) { _, t in
                            HStack(alignment: .top) {
                                Text("Queued").font(Face.sans(13, .semibold)).foregroundStyle(Ink.faint)
                                Text(t).font(Face.sans(15)).foregroundStyle(Ink.muted)
                            }
                        }
                    }
                    if let prompt = model.activePrompt {
                        AskCard(event: prompt, methods: conn.methods, since: desk.firstSeen[prompt["payload"]["ID"].str] ?? Date(), who: who) { method, params in
                            Task { await model.answer(prompt, method: method, params: params) }
                        }
                        .id("ask")
                        .disabled(model.acting)
                    }
                    TaskControls(model: model, desk: desk)
                    stats
                    Color.clear.frame(height: 1).id("end")
                }
                .padding(16)
            }
            .scrollDismissesKeyboard(.interactively)
            .defaultScrollAnchor(.bottom)
            .onChange(of: model.activePrompt?["payload"]["ID"].str) { _, id in
                if id != nil { withAnimation { proxy.scrollTo("ask", anchor: .top) } }
            }
            .onChange(of: model.loading) { _, loading in
                if !loading { proxy.scrollTo(model.activePrompt != nil ? "ask" : "end", anchor: model.activePrompt != nil ? .top : .bottom) }
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) { composer }
        .background(Ink.bg)
        .toolbar(.hidden, for: .navigationBar)
        .onAppear { model.start() }
        .onDisappear { model.stop() }
        .onChange(of: conn.state) { _, state in if state == .live { Task { await model.load() } } }
        .sheet(isPresented: $showChanges) { ChangesView(desk: desk, model: model) }
        .alert("Name this task", isPresented: $renaming) {
            TextField("Name", text: $name)
            Button("Save") { Task { _ = await model.act("session.rename", ["title": .string(name)]) } }
            Button("Cancel", role: .cancel) {}
        }
        .confirmationDialog("Delete this task's conversation for good? The files it changed stay.", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete", role: .destructive) {
                Task {
                    if await model.act("session.delete") {
                        desk.forgetLocally(model.id)
                        app.home()
                    }
                }
            }
        }
    }

    private var who: String {
        let peer = conn.hello["peer"].str
        guard let r = peer.range(of: #" via (\S+)"#, options: .regularExpression) else { return "" }
        return String(peer[r]).replacingOccurrences(of: " via ", with: "").replacingOccurrences(of: "web:", with: "")
    }

    // MARK: Header

    private var header: some View {
        VStack(alignment: .leading, spacing: 10) {
            Button { app.home() } label: {
                Label("Home", systemImage: "chevron.left").font(Face.sans(15)).foregroundStyle(Ink.muted)
            }
            .buttonStyle(.plain)
            Text(model.session?.title ?? "Task").font(Face.serif(25)).foregroundStyle(Ink.ink).lineLimit(2)
                .onLongPressGesture { if conn.has("session.rename") { name = model.session?.raw["title"].str ?? ""; renaming = true } }
            if let s = model.session {
                HStack(spacing: 8) {
                    Image(systemName: "folder").foregroundStyle(Ink.faint)
                    Text(desk.folderName(s.project)).font(Face.sans(15)).foregroundStyle(Ink.ink2)
                    if !s.branch.isEmpty {
                        Image(systemName: "arrow.triangle.branch").foregroundStyle(Ink.faint)
                        Text(s.branch).font(Face.mono(13)).foregroundStyle(Ink.muted).lineLimit(1)
                    }
                }
            }
            HStack(spacing: 10) {
                statusPill
                Spacer()
                if model.busy && conn.has("session.abort") {
                    Button { Task { await model.abort() } } label: { Label("Stop", systemImage: "stop") }.buttonStyle(PillButton())
                } else if !model.open && conn.has("session.resume") && model.session != nil {
                    Button("Resume") { Task { await model.resume() } }.buttonStyle(PillButton())
                }
                menu
            }
        }
        .padding(.bottom, 4)
    }

    private var statusPill: some View {
        let s = model.status
        let fg: Color = s.kind == "warn" ? Ink.warnInk : s.kind == "busy" ? Ink.accentLink : Ink.muted
        let dot: Color = s.kind == "warn" ? Ink.warnDot : s.kind == "busy" ? Ink.accent : Ink.ghost
        let bg: Color = s.kind == "warn" ? Ink.warnChip : Ink.surface2
        return HStack(spacing: 8) {
            Circle().fill(dot).frame(width: 8, height: 8)
            Text(s.text).font(Face.sans(15, .medium)).foregroundStyle(fg).lineLimit(1)
        }
        .padding(.horizontal, 14).padding(.vertical, 8)
        .background(bg, in: Capsule())
    }

    private var menu: some View {
        Menu {
            if conn.has("session.rename") {
                Button { name = model.session?.raw["title"].str ?? ""; renaming = true } label: { Label("Rename…", systemImage: "pencil") }
            }
            Button { showChanges = true } label: { Label("Changes", systemImage: "doc.text.magnifyingglass") }
            if conn.has("session.close") && model.open {
                Button { Task { _ = await model.act("session.close") } } label: { Label("Close", systemImage: "stop.circle") }
            }
            if conn.has("session.archive") && !model.open {
                let archived = model.session?.archived ?? false
                Button { Task { _ = await model.act("session.archive", ["archived": .bool(!archived)]) } } label: { Label(archived ? "Bring back" : "Archive", systemImage: "archivebox") }
            }
            if conn.has("session.delete") && !model.open {
                Button(role: .destructive) { confirmDelete = true } label: { Label("Delete…", systemImage: "trash") }
            }
        } label: {
            Image(systemName: "ellipsis").font(.system(size: 18, weight: .semibold)).foregroundStyle(Ink.ink2).frame(width: 40, height: 40)
        }
        .accessibilityLabel("More")
    }

    // MARK: Stats

    private var stats: some View {
        VStack(spacing: 14) {
            Rectangle().fill(Ink.line).frame(height: 1)
            HStack(alignment: .top) {
                stat("Total spend", model.spend)
                stat("Turn time", model.turnTime)
                stat("Context", model.contextShare)
            }
            if !model.info.isNull && !model.open {
                let limits = model.info["limits"]
                HStack {
                    Text("Limits").font(Face.sans(13)).foregroundStyle(Ink.faint)
                    Text(limitsText(limits) == "none" ? "None: turns run as long as they need" : limitsText(limits)).font(Face.sans(14)).foregroundStyle(Ink.ink2)
                    Spacer()
                }
            }
        }
    }

    private func stat(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label).font(Face.sans(13)).foregroundStyle(Ink.faint)
            Text(value).font(Face.sans(20)).foregroundStyle(Ink.ink)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    // MARK: Composer

    @ViewBuilder
    private var composer: some View {
        if conn.has("session.send") {
            Composer(model: model, live: conn.live)
        }
    }
}

// Composer is the reply box. Its text is its own state, so typing redraws
// the box alone and never the conversation above it.
struct Composer: View {
    let model: TaskModel
    let live: Bool
    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        VStack(spacing: 8) {
            HStack(alignment: .bottom, spacing: 10) {
                TextField(placeholder, text: $text, axis: .vertical)
                    .font(Face.sans(17))
                    .lineLimit(1...6)
                    .focused($focused)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 11)
                    .background(Ink.surface, in: RoundedRectangle(cornerRadius: 20))
                    .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(Ink.lineStrong))
                if model.busy {
                    Button("Queue") { go("queue") }
                        .buttonStyle(PillButton())
                        .disabled(!canSend)
                }
                Button { go(nil) } label: {
                    ZStack {
                        Circle().fill(Ink.accent).frame(width: 42, height: 42)
                        Image(systemName: "arrow.up").font(.system(size: 17, weight: .semibold)).foregroundStyle(.white)
                    }
                }
                .disabled(!canSend)
                .opacity(canSend ? 1 : 0.45)
                .accessibilityLabel(model.busy ? "Send and steer" : "Send")
            }
            if model.busy {
                Text("Working… send to steer, or queue for after this response.").font(Face.sans(12)).foregroundStyle(Ink.faint).frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.horizontal, 12)
        .padding(.top, 10)
        .padding(.bottom, 8)
        .background(Ink.bg.ignoresSafeArea(edges: .bottom))
        .overlay(alignment: .top) { Rectangle().fill(Ink.line).frame(height: 1) }
    }

    private func go(_ mode: String?) {
        let sent = text
        Task {
            if await model.send(sent, mode: mode), text == sent { text = "" }
        }
    }

    private var placeholder: String {
        if !model.open { return "Reply to resume this task" }
        return model.busy ? "Steer or queue a message" : "Reply"
    }

    private var canSend: Bool {
        live && !model.loading && !model.acting && model.failed == nil && !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && (model.open || model.conn.has("session.resume"))
    }
}

// PlanCard is the task's plan pinned after the conversation, with the
// steps marked done or skipped.
struct PlanCard: View {
    let steps: [String]
    let marks: [Int: JSON]
    @State private var open: Set<Int> = []

    var body: some View {
        let done = marks.values.filter { $0["state"].str == "done" }.count
        Card {
            HStack {
                Eyebrow("Plan")
                Spacer()
                Text("\(done) of \(steps.count) done").font(Face.sans(13)).foregroundStyle(Ink.faint)
            }
            ForEach(Array(steps.enumerated()), id: \.offset) { i, step in
                let mark = marks[i + 1]
                let state = mark?["state"].str ?? ""
                Button {
                    if open.contains(i) { open.remove(i) } else { open.insert(i) }
                } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Image(systemName: state == "done" ? "checkmark.circle.fill" : state == "skipped" ? "arrow.uturn.right.circle" : "circle")
                            .foregroundStyle(state == "done" ? Ink.ok : Ink.faint)
                        VStack(alignment: .leading, spacing: 4) {
                            Text(stepTitle(step)).font(Face.sans(15)).foregroundStyle(state.isEmpty ? Ink.ink : Ink.muted).strikethrough(state == "skipped").multilineTextAlignment(.leading)
                            if open.contains(i) {
                                Text(step).font(Face.sans(14)).foregroundStyle(Ink.muted)
                                if let note = mark?["note"].string, !note.isEmpty { Text(note).font(Face.sans(13)).foregroundStyle(Ink.faint) }
                            }
                        }
                        Spacer(minLength: 0)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }
}

// ChangesView lists what the task changed: a worktree's diff against its
// base (worktree.diff), or the files its writes were approved for.
struct ChangesView: View {
    let desk: Desk
    let model: TaskModel
    @Environment(\.dismiss) private var dismiss
    @State private var diff: JSON = .null
    @State private var error: String?
    @State private var loading = true

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if loading { ProgressView() }
                    if let error { Text(error).font(Face.sans(14)).foregroundStyle(Ink.bad) }
                    if !diff.isNull {
                        Text("Since \(String(diff["base"].str.prefix(7)))").font(Face.sans(14)).foregroundStyle(Ink.faint)
                        if diff["changes"].array.isEmpty { Text("Nothing changed in the worktree yet.").font(Face.sans(15)).foregroundStyle(Ink.muted) }
                        ForEach(Array(diff["changes"].array.enumerated()), id: \.offset) { _, c in
                            DiffView(detail: c["diff"].str, label: "\(c["status"].str) \(c["path"].str)")
                        }
                        if let n = diff["omitted"].int, n > 0 { Text("\(n) more files are not listed.").font(Face.sans(14)).foregroundStyle(Ink.faint) }
                    } else if !loading {
                        let changes = model.totals["changes"].array
                        if changes.isEmpty { Text("No files changed.").font(Face.sans(15)).foregroundStyle(Ink.muted) }
                        ForEach(Array(changes.enumerated()), id: \.offset) { _, c in
                            HStack {
                                Image(systemName: "doc").foregroundStyle(Ink.faint)
                                Text(c["path"].string ?? c.str).font(Face.mono(14)).foregroundStyle(Ink.ink2).lineLimit(2)
                                Spacer()
                                Text("approved").font(Face.sans(12)).foregroundStyle(Ink.faint)
                            }
                        }
                        Text("Previous versions are kept on the computer nodwyn runs on; restore one there.").font(Face.sans(13)).foregroundStyle(Ink.faint)
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Ink.bg)
            .navigationTitle("Changes")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .task { await load() }
    }

    private func load() async {
        defer { loading = false }
        await model.loadTotals()
        guard model.open, !(model.session?.worktree.isNull ?? true), desk.conn.has("worktree.diff") else { return }
        do { diff = try await desk.conn.call("worktree.diff", ["id": .string(model.id)], timeout: 40) } catch { self.error = error.localizedDescription }
    }
}
