import SwiftUI

// SidebarView is the console's sidebar as its phone drawer: a new task,
// what needs you, the tasks by folder, and the other pages.
struct SidebarView: View {
    @Environment(AppModel.self) private var app
    let desk: Desk
    @State private var showArchived = false
    @State private var collapsed: Set<String> = []

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Logo()
                Spacer()
                Button { withAnimation(.easeOut(duration: 0.2)) { app.drawer = false } } label: {
                    Image(systemName: "xmark").font(.system(size: 16, weight: .semibold)).foregroundStyle(Ink.faint).frame(width: 40, height: 40)
                }
                .accessibilityLabel("Close")
            }
            .padding(.horizontal, 16)
            .padding(.top, 8)
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    Button { app.home() } label: {
                        Label("New task", systemImage: "plus").font(Face.sans(16, .medium)).frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .buttonStyle(PillButton())
                    let waiting = desk.waiting
                    if !waiting.isEmpty {
                        VStack(alignment: .leading, spacing: 6) {
                            HStack { Eyebrow("Needs you"); Text("\(waiting.count)").font(Face.sans(12, .semibold)).foregroundStyle(Ink.warnInk) }
                            ForEach(Array(waiting.enumerated()), id: \.offset) { _, w in
                                Button { app.open(.task(w.session.id)) } label: {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(w.session.title).font(Face.sans(15, .medium)).foregroundStyle(Ink.ink).lineLimit(2)
                                        Text("\(PromptSummary(w.event).title) · \(desk.folderName(w.session.project))").font(Face.sans(13)).foregroundStyle(Ink.warnInk).lineLimit(1)
                                    }
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .padding(10)
                                    .background(Ink.warnBg, in: RoundedRectangle(cornerRadius: 10))
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                    ForEach(groups, id: \.folder) { g in
                        VStack(alignment: .leading, spacing: 2) {
                            Button {
                                if collapsed.contains(g.folder) { collapsed.remove(g.folder) } else { collapsed.insert(g.folder) }
                            } label: {
                                HStack(spacing: 6) {
                                    Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold)).rotationEffect(.degrees(collapsed.contains(g.folder) ? 0 : 90))
                                    Text(desk.folderName(g.folder)).font(Face.sans(14, .semibold))
                                    Text("\(g.tasks.count)").font(Face.sans(12)).foregroundStyle(Ink.faint)
                                    Spacer()
                                }
                                .foregroundStyle(Ink.muted)
                                .padding(.vertical, 6)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            if !collapsed.contains(g.folder) {
                                ForEach(g.tasks) { s in TaskRow(desk: desk, session: s) }
                            }
                        }
                    }
                    if desk.active.isEmpty {
                        Text("No tasks yet.").font(Face.sans(14)).foregroundStyle(Ink.faint)
                    }
                    if desk.all.contains(where: \.archived) {
                        Toggle("Show archived", isOn: $showArchived).font(Face.sans(14)).foregroundStyle(Ink.muted)
                    }
                    Divider()
                    VStack(alignment: .leading, spacing: 4) {
                        link("Schedules", "clock.arrow.circlepath", .schedules, enabled: desk.conn.has("session.list"))
                        link("Search", "magnifyingglass", .search, enabled: desk.conn.has("conversation.search"))
                        link("Settings", "gearshape", .settings, enabled: true)
                        link("Computers", "server.rack", .hosts, enabled: true)
                    }
                }
                .padding(16)
            }
        }
        .frame(maxHeight: .infinity, alignment: .top)
        .background(Ink.sidebar.ignoresSafeArea())
    }

    private var groups: [(folder: String, tasks: [Session])] {
        var order: [String] = []
        var by: [String: [Session]] = [:]
        for s in desk.all where showArchived || !s.archived {
            if by[s.project] == nil { order.append(s.project) }
            by[s.project, default: []].append(s)
        }
        return order.map { ($0, by[$0]!) }
    }

    private func link(_ title: String, _ icon: String, _ route: AppModel.Route, enabled: Bool) -> some View {
        Button { app.open(route) } label: {
            Label(title, systemImage: icon).font(Face.sans(16)).foregroundStyle(enabled ? Ink.ink2 : Ink.ghost).frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 8)
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
    }
}

// TaskRow is a task in a list: its title, its state and when it last did
// something, with the task's menu on a long press.
struct TaskRow: View {
    @Environment(AppModel.self) private var app
    let desk: Desk
    let session: Session
    @State private var renaming = false
    @State private var name = ""
    @State private var confirmDelete = false

    var body: some View {
        Button { app.open(.task(session.id)) } label: {
            HStack(alignment: .top, spacing: 10) {
                Circle().fill(dot).frame(width: 8, height: 8).padding(.top, 6)
                VStack(alignment: .leading, spacing: 2) {
                    Text(session.title).font(Face.sans(15, .medium)).foregroundStyle(session.archived ? Ink.faint : Ink.ink).lineLimit(2).multilineTextAlignment(.leading)
                    Text([state, session.branch.isEmpty ? "" : session.branch, ago(session.lastEvent)].filter { !$0.isEmpty }.joined(separator: " · "))
                        .font(Face.sans(13)).foregroundStyle(Ink.faint).lineLimit(1)
                }
                Spacer(minLength: 0)
            }
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu {
            if desk.conn.has("session.rename") {
                Button { name = session.raw["title"].str; renaming = true } label: { Label("Rename", systemImage: "pencil") }
            }
            if desk.conn.has("session.close") && session.open {
                Button { Task { await act("session.close") } } label: { Label("Close", systemImage: "stop.circle") }
            }
            if desk.conn.has("session.archive") && !session.open {
                Button { Task { await act("session.archive", ["archived": .bool(!session.archived)]) } } label: { Label(session.archived ? "Bring back" : "Archive", systemImage: "archivebox") }
            }
            if desk.conn.has("session.delete") && !session.open {
                Button(role: .destructive) { confirmDelete = true } label: { Label("Delete…", systemImage: "trash") }
            }
        }
        .alert("Name this task", isPresented: $renaming) {
            TextField("Name", text: $name)
            Button("Save") { Task { await act("session.rename", ["title": .string(name)]) } }
            Button("Cancel", role: .cancel) {}
        }
        .confirmationDialog("Delete this task's conversation for good? The files it changed stay.", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete", role: .destructive) { Task { await act("session.delete") } }
        }
    }

    private var dot: Color {
        if session.needsAnswer { return Ink.warnDot }
        if session.busy { return Ink.accent }
        if session.open { return Ink.okDot }
        return Ink.ghost
    }

    private var state: String {
        if session.needsAnswer { return "Waiting for you" }
        if session.busy { return "Working" }
        return session.open ? "Open" : ""
    }

    private func act(_ method: String, _ params: JSON = [:]) async {
        var all = params.object
        all["id"] = .string(session.id)
        do {
            _ = try await desk.conn.call(method, .object(all))
            if method == "session.delete" { desk.forgetLocally(session.id) }
            await desk.refresh()
        } catch {
            desk.error = error.localizedDescription
        }
    }
}
