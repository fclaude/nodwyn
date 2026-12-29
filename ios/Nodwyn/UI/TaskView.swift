import PhotosUI
import SwiftUI
import UniformTypeIdentifiers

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
                // Not a lazy stack: near its end one was laid out again
                // without end when a question or a reply arrived, and the
                // app stopped answering (2026-12-22). The transcript's
                // shown entries bound what is laid out instead.
                VStack(alignment: .leading, spacing: 18) {
                    header
                    if let n = model.notice { Banner(text: n) { model.notice = nil } }
                    if model.transcript.from > 0 {
                        Button("Show earlier messages") {
                            // What was first stays where it is read.
                            let first = model.transcript.shown.first?.id
                            model.transcript.showEarlier()
                            Task { if let first { proxy.scrollTo(first, anchor: .top) } }
                        }
                        .buttonStyle(PillButton())
                    } else if model.earlier {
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
                    let undo: ((Int) -> Void)? = conn.has("session.undo_turn") ? { turn in Task { await model.undoTurn(turn) } } : nil
                    ForEach(model.transcript.shown) { node in TurnView(node: node, version: version, undo: undo, canUndo: !model.busy && !model.acting && conn.live) }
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
                if (model.busy || model.session.map { !$0.run.isNull } ?? false) && conn.has("session.abort") {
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
    @State private var draft = Draft()
    @FocusState private var focused: Bool
    @State private var pickingPhotos = false
    @State private var photos: [PhotosPickerItem] = []
    @State private var pickingFiles = false

    var body: some View {
        VStack(spacing: 8) {
            if !model.attachments.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(model.attachments) { file in
                            HStack(spacing: 6) {
                                Image(systemName: file.isImage ? "photo" : "doc").font(.system(size: 12))
                                Text(file.name).font(Face.sans(13, .medium)).lineLimit(1)
                                Text(sizeOf(file.data.count)).font(Face.sans(12)).foregroundStyle(Ink.faint)
                                if !model.uploading {
                                    Button { model.attachments.removeAll { $0.id == file.id } } label: { Image(systemName: "xmark").font(.system(size: 11, weight: .semibold)) }
                                        .foregroundStyle(Ink.faint).accessibilityLabel("Remove \(file.name)")
                                }
                            }
                            .padding(.horizontal, 10).padding(.vertical, 6)
                            .background(Ink.surface, in: Capsule())
                        }
                    }
                }
            }
            HStack(alignment: .bottom, spacing: 10) {
                if canAttach {
                    Menu {
                        Button { pickingPhotos = true } label: { Label("Photo library", systemImage: "photo.on.rectangle") }
                        Button { pickingFiles = true } label: { Label("Files", systemImage: "folder") }
                    } label: {
                        Image(systemName: "paperclip").font(.system(size: 18, weight: .medium)).foregroundStyle(Ink.ink2).frame(width: 36, height: 42)
                    }
                    .accessibilityLabel("Attach a file")
                    .disabled(model.busy || model.uploading || model.acting || !live)
                }
                TextField(placeholder, text: Binding(get: { draft.text }, set: { draft.text = $0 }), axis: .vertical)
                    .font(Face.sans(17))
                    .lineLimit(1...6)
                    .focused($focused)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 11)
                    .background(Ink.surface, in: RoundedRectangle(cornerRadius: 20))
                    .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(Ink.lineStrong))
                if model.busy && !running {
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
            if model.uploading {
                Text("Attaching… an image waits for your answer above.").font(Face.sans(12)).foregroundStyle(Ink.faint).frame(maxWidth: .infinity, alignment: .leading)
            } else if running {
                Text("Working by itself. Stop it to say something.").font(Face.sans(12)).foregroundStyle(Ink.faint).frame(maxWidth: .infinity, alignment: .leading)
            } else if model.busy {
                Text("Working… send to steer, or queue for after this response.").font(Face.sans(12)).foregroundStyle(Ink.faint).frame(maxWidth: .infinity, alignment: .leading)
            } else if offersRun {
                Toggle(isOn: Binding(get: { draft.unattended }, set: { draft.unattended = $0 })) {
                    Text(draft.unattended ? "Run unattended: any question is answered no" : "Run unattended").font(Face.sans(14)).foregroundStyle(draft.unattended ? Ink.warnInk : Ink.muted)
                }
                .padding(.horizontal, 4)
            }
        }
        .padding(.horizontal, 12)
        .padding(.top, 10)
        .padding(.bottom, 8)
        .background(Ink.bg.ignoresSafeArea(edges: .bottom))
        .overlay(alignment: .top) { Rectangle().fill(Ink.line).frame(height: 1) }
        // A question that comes as the keyboard is up had its buttons under
        // it: the keyboard goes, unless something is being typed.
        .onChange(of: model.activePrompt != nil) { _, asked in if asked && draft.text.isEmpty { focused = false } }
        .photosPicker(isPresented: $pickingPhotos, selection: $photos, maxSelectionCount: 10, matching: .images)
        .onChange(of: photos) { _, items in
            guard !items.isEmpty else { return }
            photos = []
            Task {
                for (i, item) in items.enumerated() {
                    guard let photo = await PhotoFile.make(item, index: items.count > 1 ? i + 1 : 0) else {
                        model.notice = "Could not read a chosen photo."
                        continue
                    }
                    model.attach(name: photo.name, data: photo.data)
                }
            }
        }
        .fileImporter(isPresented: $pickingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            switch result {
            case .success(let urls):
                for url in urls {
                    let scoped = url.startAccessingSecurityScopedResource()
                    defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                    if let data = try? Data(contentsOf: url) { model.attach(name: url.lastPathComponent, data: data) } else { model.notice = "Could not read \(url.lastPathComponent)." }
                }
            case .failure(let error):
                model.notice = error.localizedDescription
            }
        }
    }

    // A file goes to an open, idle task, as the console's paperclip does;
    // a console that only reads takes none.
    private var canAttach: Bool { model.open && model.conn.has("session.send") }

    // running is a run at work, between its turns too: it owns the
    // conversation until it ends or is stopped.
    private var running: Bool { model.session.map { !$0.run.isNull } ?? false }

    // A message to an open, idle task can start a run, once there is one: the
    // switch is not a row of every conversation.
    private var offersRun: Bool { model.open && model.conn.has("session.run") && model.activePrompt == nil && !draft.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    private func go(_ mode: String?) {
        let sent = draft.text
        let alone = draft.unattended && offersRun
        Task {
            _ = await draft.send(sent) {
                await model.send(sent, mode: mode, unattended: alone)
            }
        }
    }

    private var placeholder: String {
        if !model.open { return "Reply to resume this task" }
        if running { return "Working by itself" }
        return model.busy ? "Steer or queue a message" : "Reply"
    }

    private var canSend: Bool {
        live && !running && !model.loading && !model.acting && !model.uploading && model.failed == nil && !draft.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && (model.open || model.conn.has("session.resume"))
    }
}

// PhotoFile makes a chosen photo a file the daemon takes as an image. It is
// drawn again, as PNG when it was one and as JPEG otherwise (a HEIC from
// the camera included), so what the photo carries besides its pixels (where
// it was taken, the camera) does not go to the model; a GIF goes as it is,
// to keep its frames. One over the daemon's limit for an image is made
// smaller until it fits.
enum PhotoFile {
    static func make(_ item: PhotosPickerItem, index: Int) async -> (name: String, data: Data)? {
        guard let data = try? await item.loadTransferable(type: Data.self) else { return nil }
        let stamp = Date().formatted(.verbatim("\(year: .defaultDigits)\(month: .twoDigits)\(day: .twoDigits)-\(hour: .twoDigits(clock: .twentyFourHour, hourCycle: .zeroBased))\(minute: .twoDigits)\(second: .twoDigits)", timeZone: .current, calendar: .current))
        return encode(data, type: item.supportedContentTypes.first, base: "photo-\(stamp)\(index > 0 ? "-\(index)" : "")")
    }

    static func encode(_ data: Data, type: UTType?, base: String) -> (name: String, data: Data)? {
        if type?.conforms(to: .gif) == true, data.count <= Attachment.maxImageBytes { return ("\(base).gif", data) }
        guard var image = UIImage(data: data) else { return nil }
        if type?.conforms(to: .png) == true, let png = image.pngData(), png.count <= Attachment.maxImageBytes { return ("\(base).png", png) }
        var quality = 0.85
        while true {
            guard let jpeg = image.jpegData(compressionQuality: quality) else { return nil }
            if jpeg.count <= Attachment.maxImageBytes { return ("\(base).jpg", jpeg) }
            // Smaller by a quarter each time, and a little more compressed.
            let size = CGSize(width: image.size.width * 0.75, height: image.size.height * 0.75)
            guard size.width >= 64 else { return nil }
            image = UIGraphicsImageRenderer(size: size).image { _ in image.draw(in: CGRect(origin: .zero, size: size)) }
            quality = max(0.6, quality - 0.05)
        }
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

// ChangesView lists what the task changed (worktree.diff): in a worktree
// against its base, in the folder itself since its first message, when the
// folder was kept before it; or the files its writes were approved for. On an
// open task it writes a review, as the console's Review does: tap a
// line, or a file's Comment, and send the comments as one message
// (worktree.review).
struct ChangesView: View {
    let desk: Desk
    @Bindable var model: TaskModel
    @Environment(\.dismiss) private var dismiss
    @State private var diff: JSON = .null
    @State private var error: String?
    @State private var loading = true
    @State private var composing: Target?
    @State private var sendError: String?

    // Target is where a comment being written goes: a line of a file as it
    // is now, or the whole file.
    struct Target: Identifiable {
        var path: String
        var line: Int?
        var id: String { "\(path):\(line ?? 0)" }
    }

    private var reviewing: Bool { model.open && desk.conn.has("worktree.review") && !diff.isNull }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if loading { ProgressView() }
                    if let error { Text(error).font(Face.sans(14)).foregroundStyle(Ink.bad) }
                    if !diff.isNull {
                        Text(diff["base"].str.isEmpty ? "Since this task began, by it or by you" : "Since \(String(diff["base"].str.prefix(7)))").font(Face.sans(14)).foregroundStyle(Ink.faint)
                        if diff["changes"].array.isEmpty { Text("Nothing has changed yet.").font(Face.sans(15)).foregroundStyle(Ink.muted) }
                        if reviewing && !diff["changes"].array.isEmpty {
                            Text("Tap a line to comment on it; the comments go to the task as one message.").font(Face.sans(13)).foregroundStyle(Ink.faint)
                        }
                        ForEach(Array(diff["changes"].array.enumerated()), id: \.offset) { _, c in
                            let path = c["path"].str
                            VStack(alignment: .leading, spacing: 6) {
                                DiffView(detail: c["diff"].str, label: "\(c["status"].str) \(path)",
                                         comment: reviewing ? { line in composing = Target(path: path, line: line) } : nil,
                                         commented: model.review.lines(in: path))
                                if reviewing {
                                    Button { composing = Target(path: path, line: nil) } label: { Label("Comment on the file", systemImage: "text.bubble") }
                                        .buttonStyle(PillButton(kind: .ghost))
                                }
                            }
                        }
                        if let n = diff["omitted"].int, n > 0 { Text("\(n) more files are not listed.").font(Face.sans(14)).foregroundStyle(Ink.faint) }
                        if reviewing && !model.review.isEmpty { reviewCard }
                    } else if !loading {
                        let changed = changedFiles(model.totals)
                        if changed.isEmpty { Text(model.totals["files"].isNull ? "nodwyn allowed no writes. What the task's commands changed is not known." : "No files changed.").font(Face.sans(15)).foregroundStyle(Ink.muted) }
                        ForEach(Array(changed.enumerated()), id: \.offset) { _, c in
                            HStack {
                                Image(systemName: "doc").foregroundStyle(Ink.faint)
                                Text(c.path).font(Face.mono(14)).foregroundStyle(Ink.ink2).lineLimit(2)
                                Spacer()
                                Text(c.word).font(Face.sans(12)).foregroundStyle(Ink.faint)
                            }
                        }
                        if let n = model.totals["files"]["omitted"].int, n > 0 { Text("\(n) more files are not listed.").font(Face.sans(14)).foregroundStyle(Ink.faint) }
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
            .sheet(item: $composing) { target in
                CommentSheet(target: target) { text in model.review.add(path: target.path, line: target.line, text: text) }
            }
        }
        .task { await load() }
    }

    // reviewCard lists the comments not yet sent, an overall note, and
    // Send, which waits while the task is working: the daemon refuses a
    // review then.
    private var reviewCard: some View {
        Card {
            HStack {
                Eyebrow("Your review")
                Spacer()
                Text("\(model.review.comments.count) comment\(model.review.comments.count == 1 ? "" : "s")").font(Face.sans(13)).foregroundStyle(Ink.faint)
            }
            ForEach(Array(model.review.comments.enumerated()), id: \.offset) { i, c in
                HStack(alignment: .top, spacing: 8) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(c.line.map { "\(c.path):\($0)" } ?? "\(c.path) (the file)").font(Face.mono(12)).foregroundStyle(Ink.faint).lineLimit(1).truncationMode(.middle)
                        Text(c.text).font(Face.sans(15)).foregroundStyle(Ink.ink)
                    }
                    Spacer(minLength: 0)
                    Button { model.review.comments.remove(at: i) } label: { Image(systemName: "xmark").font(.system(size: 13, weight: .semibold)) }
                        .foregroundStyle(Ink.faint).accessibilityLabel("Remove this comment")
                }
            }
            TextField("A note for the whole review (optional)", text: $model.review.note, axis: .vertical)
                .font(Face.sans(15)).lineLimit(1...4).padding(10)
                .background(Ink.surface2, in: RoundedRectangle(cornerRadius: 10))
            if let sendError { Text(sendError).font(Face.sans(13)).foregroundStyle(Ink.bad) }
            if model.busy { Text("Wait for this response to end to send the review.").font(Face.sans(13)).foregroundStyle(Ink.faint) }
            Button("Send review") {
                Task {
                    if await model.sendReview() { dismiss() } else { sendError = model.notice }
                }
            }
            .buttonStyle(PillButton(kind: .accent))
            .disabled(model.busy || model.acting || !desk.conn.live)
        }
    }

    private func load() async {
        defer { loading = false }
        await model.loadTotals()
        // A message whose folder was kept before it (turn.snapshot) has a turn.
        let kept = model.transcript.nodes.contains { $0.turn != 0 }
        guard model.open, kept || !(model.session?.worktree.isNull ?? true), desk.conn.has("worktree.diff") else { return }
        do { diff = try await desk.conn.call("worktree.diff", ["id": .string(model.id)], timeout: 40) } catch { self.error = error.localizedDescription }
    }
}

// CommentSheet writes one review comment.
struct CommentSheet: View {
    let target: ChangesView.Target
    let save: (String) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 12) {
                Text(target.line.map { "\(target.path), line \($0)" } ?? "\(target.path), the whole file").font(Face.mono(13)).foregroundStyle(Ink.faint)
                TextField("Your comment", text: $text, axis: .vertical)
                    .font(Face.sans(17)).lineLimit(3...10).focused($focused).padding(12)
                    .background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                    .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.lineInput))
                Spacer()
            }
            .padding(16)
            .background(Ink.bg)
            .navigationTitle("Comment")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Add") { save(text); dismiss() }.disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .onAppear { focused = true }
        }
        .presentationDetents([.medium])
    }
}
