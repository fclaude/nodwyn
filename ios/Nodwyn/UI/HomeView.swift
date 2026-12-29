import SwiftUI

// effortLabel is how an effort word reads (modelpicker.js).
func effortLabel(_ effort: String) -> String {
    if effort == "xhigh" { return "Extra high" }
    return effort.isEmpty ? "Provider default" : effort.prefix(1).uppercased() + effort.dropFirst()
}

// choiceLabel names a model choice as the pickers do: config.toml's
// [control] model by its id, any other by its name.
func choiceLabel(_ c: JSON) -> String {
    c["name"].str == "control" ? c["model"].str : c["name"].str
}

// judgeLabel names a judge as the pickers list it.
func judgeLabel(_ j: JSON?) -> String {
    guard let j else { return "No judge" }
    let kinds = ["jev": "Jev", "openai": "OpenAI Decisions"]
    if let kind = kinds[j["provider"].str], kind != j["name"].str { return "\(j["name"].str) · \(kind)" }
    return j["name"].str
}

// Draft holds what is typed into Home's ask box. Only the box and the send
// button read it, so a keystroke redraws them and not the page around them,
// whose task lists and folder chips are costly to lay out.
@MainActor
@Observable
final class Draft {
    var text = ""
    var empty: Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
}

// HomeView is the console's Home on a phone: what needs you, the ask bar
// that starts a task, the folders, and what is running and finished.
struct HomeView: View {
    @Environment(AppModel.self) private var app
    let desk: Desk
    @State private var draft = Draft()
    @State private var folder = ""
    @State private var typed = "" // a folder given by its path, until a task there lists it
    @State private var model = "" // a choice's name, "" for the default
    @State private var effort: String?
    @State private var judge: String? // nil for the default, "" for none
    @State private var worktree: Bool?
    @State private var unattended = false // for the task being written, and never kept
    @State private var starting = false
    @State private var failure: String?
    @State private var addingFolder = false
    @State private var newFolder = ""
    @FocusState private var focused: Bool

    private var conn: Connection { desk.conn }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 26) {
                if let e = desk.error { Banner(text: e, bad: true) { desk.error = nil } }
                needsYou
                Text("What should we get done?").font(Face.serif(36)).foregroundStyle(Ink.ink).fixedSize(horizontal: false, vertical: true)
                ask
                folders
                // As the console's desk.js running() and recent(): a task
                // waiting for an answer is not finished, and an unattended
                // run between turns is still running.
                section("Running", desk.active.filter { $0.open && !$0.needsAnswer && ($0.busy || !$0.run.isNull) })
                section("Recently finished", Array(desk.active.filter { !($0.open && ($0.needsAnswer || $0.busy || !$0.run.isNull)) }.prefix(8)))
            }
            .padding(16)
            .padding(.bottom, 40)
        }
        .scrollDismissesKeyboard(.interactively)
        .refreshable { await desk.refresh() }
        .background(Ink.bg)
        .toolbar(.hidden, for: .navigationBar)
        .onAppear { if folder.isEmpty { folder = desk.lastFolder.isEmpty ? (desk.folders.first ?? "") : desk.lastFolder } }
        .onChange(of: desk.folders) { _, list in if folder.isEmpty || !(list.contains(folder) || folder == typed) { folder = desk.lastFolder.isEmpty ? (list.first ?? "") : desk.lastFolder } }
    }

    // MARK: Needs you

    @ViewBuilder
    private var needsYou: some View {
        let waiting = desk.waiting
        if !waiting.isEmpty {
            VStack(alignment: .leading, spacing: 12) {
                Eyebrow("Needs you")
                ForEach(Array(waiting.enumerated()), id: \.offset) { _, w in
                    let s = PromptSummary(w.event)
                    Card(warn: true) {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            Tag(text: s.kind, mono: false)
                            if !s.tool.isEmpty { Text(s.tool).font(Face.mono(14)).foregroundStyle(Ink.warnInk) }
                            Spacer()
                            Text(ago(desk.firstSeen[w.event["payload"]["ID"].str])).font(Face.sans(13)).foregroundStyle(Ink.faint)
                        }
                        Text(s.title).font(Face.sans(18, .semibold)).foregroundStyle(Ink.ink)
                        Text("\(oneLine(w.session.title, 80)) · \(desk.folderName(w.session.project))").font(Face.sans(14)).foregroundStyle(Ink.muted)
                        HStack(spacing: 10) {
                            Button("Review") { app.open(.task(w.session.id)) }.buttonStyle(PillButton(kind: .invert))
                            if plainConfirm(w.event) && conn.has("session.answer") {
                                Button("Allow once") { Task { await allowOnce(w.session.id, w.event) } }.buttonStyle(PillButton())
                            }
                        }
                    }
                }
            }
        }
    }

    private func allowOnce(_ id: String, _ event: JSON) async {
        do {
            _ = try await conn.call("session.answer", ["id": .string(id), "prompt_id": event["payload"]["ID"], "reply": "y"])
        } catch {
            desk.error = "\(error.localizedDescription) Nothing was retried; check the task before answering again."
        }
        await desk.refreshAttention()
    }

    // MARK: Ask

    private var canStart: Bool { conn.has("session.open") && conn.has("session.send") }
    private var choices: [JSON] { desk.settings["choices"].array }
    private var judges: [JSON] { desk.settings["judges"].array }
    // The console offers what the bridge lets this device do: a device that
    // only answers starts tasks on the default model, with Settings' judge
    // and approvals (ADR 30).
    private var canChoose: Bool { conn.live && conn.has("session.model.set") && !choices.isEmpty }
    private var canJudge: Bool { canChoose && conn.has("session.judge.set") }
    private var worktreeDefault: Bool { noWorktree == nil && desk.workspace(folder)?["git"].bool ?? false }
    /// Why the folder cannot have a worktree, where the daemon said so.
    private var noWorktree: String? {
        guard let named = desk.workspace(folder) else { return nil }
        if !named["git"].bool { return "Only a git repository can have worktrees, and this folder is not one." }
        return named["no_commit"].bool ? "A worktree starts from a commit, and this repository has none yet." : nil
    }
    private var inWorktree: Bool { conn.has("worktree.open") && noWorktree == nil && (worktree ?? worktreeDefault) }

    private var unready: String? {
        if starting { return "A task is starting." }
        if !conn.live { return "Disconnected." }
        if folder.isEmpty { return "Choose a folder to work in." }
        return nil
    }

    private var ask: some View {
        VStack(alignment: .leading, spacing: 14) {
            AskEditor(draft: draft, focused: $focused)
            if canChoose {
                VStack(spacing: 0) {
                    HStack(spacing: 0) {
                        if canChoose { picker("Model", value: modelLabel) { modelMenu } }
                    }
                    if canJudge {
                        Rectangle().fill(Ink.line).frame(height: 1)
                        picker("Judge", value: judgeValue) {
                            ForEach(Array(judges.enumerated()), id: \.offset) { _, j in
                                Button(j["default"].bool ? "\(judgeLabel(j)) (default)" : judgeLabel(j)) { judge = j["default"].bool ? nil : j["name"].str }
                            }
                            Button(defaultJudge.isEmpty ? "No judge (default)" : "No judge") { judge = defaultJudge.isEmpty ? nil : "" }
                        }
                    }
                }
                .background(Ink.bg, in: RoundedRectangle(cornerRadius: 12))
                .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Ink.line))
            }
            if conn.has("worktree.open") && !folder.isEmpty {
                Toggle(isOn: Binding(get: { inWorktree }, set: { worktree = $0 })) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("In a worktree").font(Face.sans(15, .medium)).foregroundStyle(Ink.ink2)
                        Text(noWorktree ?? "On a branch of its own: it does not touch the files you or other tasks are working on.").font(Face.sans(13)).foregroundStyle(Ink.faint)
                    }
                }
                .disabled(noWorktree != nil)
            }
            if conn.has("session.run") {
                Toggle(isOn: $unattended) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Run unattended").font(Face.sans(15, .medium)).foregroundStyle(Ink.ink2)
                        Text("It keeps going until the work is done or a turn changes nothing. Any question is answered no.").font(Face.sans(13)).foregroundStyle(Ink.faint)
                    }
                }
            }
            HStack {
                if let why = unready {
                    Text(why).font(Face.sans(13)).foregroundStyle(Ink.warnInk)
                }
                Spacer()
                SendButton(draft: draft, starting: starting, enabled: canStart && unready == nil) { Task { await start() } }
            }
            if let failure { Banner(text: failure, bad: true) { self.failure = nil } }
        }
        .padding(14)
        .background(Ink.surface, in: RoundedRectangle(cornerRadius: 18))
        .overlay(RoundedRectangle(cornerRadius: 18).strokeBorder(Ink.lineStrong))
    }

    // modelMenu lists the models, each with the efforts it takes.
    @ViewBuilder
    private var modelMenu: some View {
        ForEach(Array(choices.enumerated()), id: \.offset) { _, c in
            let efforts = c["efforts"].array.compactMap(\.string)
            let label = c["default"].bool ? "\(choiceLabel(c)) (default)" : choiceLabel(c)
            if efforts.isEmpty {
                Button(label) { pick(c, nil) }
            } else {
                Menu(label) {
                    ForEach(efforts, id: \.self) { e in
                        Button(e == c["effort"].str ? "\(effortLabel(e)) (default)" : effortLabel(e)) { pick(c, e) }
                    }
                }
            }
        }
    }

    private func pick(_ c: JSON, _ e: String?) {
        if c["default"].bool && (e == nil || e == c["effort"].str) {
            model = ""
            effort = nil
        } else {
            model = c["name"].str
            effort = e
        }
    }

    private func picker<Content: View>(_ label: String, value: String, @ViewBuilder content: () -> Content) -> some View {
        Menu { content() } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text(label).font(Face.sans(12)).foregroundStyle(Ink.faint)
                HStack {
                    Text(value).font(Face.sans(16)).foregroundStyle(Ink.ink).lineLimit(1)
                    Spacer(minLength: 2)
                    Image(systemName: "chevron.down").font(.system(size: 11, weight: .semibold)).foregroundStyle(Ink.faint)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
    }

    private var modelLabel: String {
        if model.isEmpty { return "\(desk.defaultModel) (default)" }
        let name = choices.first { $0["name"].str == model }.map(choiceLabel) ?? model
        return effort.map { "\(name) · \(effortLabel($0))" } ?? name
    }

    private var defaultJudge: String { judges.first { $0["default"].bool }?["name"].str ?? "" }

    private var judgeValue: String {
        if judges.isEmpty { return "None set up" }
        guard let judge else { return defaultJudge.isEmpty ? "No judge (default)" : "\(judgeLabel(judges.first { $0["default"].bool })) (default)" }
        return judge.isEmpty ? "No judge" : judgeLabel(judges.first { $0["name"].str == judge })
    }

    // start opens the task and sends the message, as Home's ask bar does: a
    // refusal before a task opened says so plainly, and a lost connection
    // or a timeout may have started one, so it says to check the list.
    private func start() async {
        guard unready == nil, !draft.empty else { return }
        starting = true
        failure = nil
        defer { starting = false }
        var params: [String: JSON] = ["repo": .string(folder)]
        if canChoose && !model.isEmpty {
            params["name"] = .string(model)
            if let effort { params["effort"] = .string(effort) }
        }
        if canJudge, let judge { params["judge"] = .string(judge) }
        var opened = ""
        let text = draft.text
        do {
            let info = try await conn.call(inWorktree ? "worktree.open" : "session.open", .object(params))
            opened = info["id"].str
            _ = try await conn.call(unattended && conn.has("session.run") ? "session.run" : "session.send", ["id": .string(opened), "text": .string(text)])
            // Only clear what was sent: a word typed while the task started
            // stays in the box, as the task page's composer keeps it.
            if draft.text == text {
                draft.text = ""
                unattended = false
                focused = false
            }
            await desk.refresh()
            app.open(.task(opened))
        } catch {
            let message = error.localizedDescription
            let uncertain = message.range(of: "retried|timed out|Disconnected|Connection lost|Reconnecting", options: .regularExpression) != nil
            if opened.isEmpty && !uncertain {
                failure = "The task did not start: \(message.replacingOccurrences(of: #"^[a-z]+(\.[a-z]+)+: "#, with: "", options: .regularExpression))"
            } else {
                failure = "\(message) Nothing was retried; check the task list before starting again."
            }
            await desk.refresh()
        }
    }

    // MARK: Folders

    private var folders: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Work in").font(Face.sans(16)).foregroundStyle(Ink.muted)
            FlowLayout(spacing: 8) {
                ForEach(offered, id: \.self) { f in
                    Button { folder = f; worktree = nil } label: {
                        Text(desk.folderName(f)).font(Face.sans(16))
                            .padding(.horizontal, 16).padding(.vertical, 9)
                            .foregroundStyle(folder == f ? Ink.invertFg : Ink.ink)
                            .background(folder == f ? Ink.invertBg : Color.clear, in: Capsule())
                            .overlay(Capsule().strokeBorder(folder == f ? Color.clear : Ink.lineStrong))
                    }
                    .buttonStyle(.plain)
                }
                if canStart {
                    Button { addingFolder = true } label: {
                        Label("Add a folder", systemImage: "plus").font(Face.sans(16))
                            .padding(.horizontal, 16).padding(.vertical, 9)
                            .foregroundStyle(Ink.muted)
                            .overlay(Capsule().strokeBorder(Ink.lineStrong, style: StrokeStyle(lineWidth: 1, dash: [4, 3])))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .alert("Add a folder", isPresented: $addingFolder) {
            TextField("/absolute/path/on/that/computer", text: $newFolder).textInputAutocapitalization(.never).autocorrectionDisabled()
            Button("Add") { Task { await addFolder() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("The folder's absolute path on the computer nodwyn runs on.")
        }
    }

    // offered is the desk's folders, and the one the person typed.
    private var offered: [String] { typed.isEmpty || desk.folders.contains(typed) ? desk.folders : [typed] + desk.folders }

    // addFolder starts the next task in the folder typed, as the console
    // does. A device that may not change nodwyn's setup cannot name the
    // folder a workspace: the task it starts there puts it in the list.
    private func addFolder() async {
        var path = newFolder.trimmingCharacters(in: .whitespaces)
        while path.count > 1, path.hasSuffix("/") { path.removeLast() }
        guard path.hasPrefix("/") else {
            desk.error = "Give the folder's full path, starting with /."
            return
        }
        guard conn.has("workspace.save") else {
            typed = path
            folder = path
            worktree = nil
            newFolder = ""
            return
        }
        do {
            _ = try await conn.call("workspace.save", ["path": .string(path), "name": .string(basename(path)), "mounts": []])
            await desk.refreshWorkspaces()
            folder = path
            newFolder = ""
        } catch { desk.error = "Could not add the folder: \(error.localizedDescription)" }
    }

    // MARK: Lists

    /// A list with its heading, and nothing at all for an empty one.
    @ViewBuilder
    private func section(_ title: String, _ list: [Session]) -> some View {
        if !list.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Eyebrow(title)
                ForEach(list) { s in
                    Button { app.open(.task(s.id)) } label: {
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(alignment: .firstTextBaseline) {
                                Text(s.title).font(Face.sans(16, .medium)).foregroundStyle(Ink.ink).lineLimit(2).multilineTextAlignment(.leading)
                                Spacer()
                                Text(ago(s.lastEvent)).font(Face.sans(13)).foregroundStyle(Ink.faint)
                            }
                            Text([s.changedWords, desk.folderName(s.project)].compactMap { $0 }.joined(separator: " · "))
                                .font(Face.sans(14)).foregroundStyle(Ink.muted)
                        }
                        .padding(.vertical, 8)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Divider()
                }
            }
        }
    }

}

// AskEditor is the ask box's text field: the only view a keystroke redraws.
struct AskEditor: View {
    @Bindable var draft: Draft
    var focused: FocusState<Bool>.Binding

    var body: some View {
        ZStack(alignment: .topLeading) {
            if draft.text.isEmpty {
                Text("Fix a failing test, tidy a folder, answer an email, reconcile a spreadsheet…").font(Face.sans(18)).foregroundStyle(Ink.ghost).padding(.top, 8).padding(.leading, 5)
                    .allowsHitTesting(false)
            }
            TextEditor(text: $draft.text)
                .font(Face.sans(18))
                .foregroundStyle(Ink.ink)
                .scrollContentBackground(.hidden)
                .frame(minHeight: 110)
                .focused(focused)
                .accessibilityLabel("Describe the task")
        }
    }
}

// SendButton starts the task; it reads the draft only to know whether there
// is one.
struct SendButton: View {
    let draft: Draft
    let starting: Bool
    let enabled: Bool
    let action: () -> Void

    var body: some View {
        let on = enabled && !draft.empty
        Button(action: action) {
            ZStack {
                Circle().fill(Ink.accent).frame(width: 48, height: 48)
                if starting { ProgressView().tint(.white) } else { Image(systemName: "arrow.up").font(.system(size: 19, weight: .semibold)).foregroundStyle(.white) }
            }
        }
        .disabled(!on)
        .opacity(on ? 1 : 0.5)
        .accessibilityLabel("Start the task")
    }
}

// FlowLayout lays chips out in rows, wrapping as a line fills.
struct FlowLayout: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, row: CGFloat = 0, widest: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > 0 && x + size.width > width {
                y += row + spacing
                x = 0
                row = 0
            }
            x += size.width + spacing
            row = max(row, size.height)
            widest = max(widest, x - spacing)
        }
        return CGSize(width: min(widest, width), height: y + row)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, row: CGFloat = 0
        for s in subviews {
            let size = s.sizeThatFits(.unspecified)
            if x > bounds.minX && x + size.width > bounds.maxX {
                y += row + spacing
                x = bounds.minX
                row = 0
            }
            s.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(size))
            x += size.width + spacing
            row = max(row, size.height)
        }
    }
}
