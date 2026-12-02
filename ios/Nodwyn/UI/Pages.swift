import SwiftUI

// PageHeader is the top of a page other than Home: a way back and a title.
struct PageHeader: View {
    @Environment(AppModel.self) private var app
    var title: String
    var lede = ""
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button { app.home() } label: { Label("Home", systemImage: "chevron.left").font(Face.sans(15)).foregroundStyle(Ink.muted) }.buttonStyle(.plain)
            Text(title).font(Face.serif(32)).foregroundStyle(Ink.ink)
            if !lede.isEmpty { Text(lede).font(Face.sans(15)).foregroundStyle(Ink.muted) }
        }
    }
}

// WorkflowsView is the console's Workflows page as a paired device has it
// (protocol.md, ADR 53): every workflow with its state and today's runs, to
// pause, check or run now. Making and changing one stays with the console.
struct WorkflowsView: View {
    @Environment(AppModel.self) private var app
    let desk: Desk
    @State private var list: [JSON] = []
    @State private var error: String?
    @State private var loading = true
    private var conn: Connection { desk.conn }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                PageHeader(title: "Workflows", lede: "Timetables and the workflows that watch a source. Make or change one in the console.")
                if let error { Banner(text: error, bad: true) { self.error = nil } }
                if loading { ProgressView() } else if list.isEmpty { Text("No workflows yet.").font(Face.sans(16)).foregroundStyle(Ink.muted) }
                ForEach(Array(list.enumerated()), id: \.offset) { _, w in
                    let d = w["definition"].isNull ? w : w["definition"]
                    let paused = d["paused"].bool || w["paused"].bool
                    Card {
                        HStack(alignment: .firstTextBaseline) {
                            Text(d["name"].string ?? w["name"].str).font(Face.sans(18, .semibold)).foregroundStyle(Ink.ink)
                            Spacer()
                            if w["running"].bool { Text("running").font(Face.sans(12, .semibold)).foregroundStyle(Ink.accentLink) }
                            if paused { Text("paused").font(Face.sans(12, .semibold)).foregroundStyle(Ink.warnInk) }
                        }
                        if !w["sentence"].str.isEmpty { Text(w["sentence"].str).font(Face.sans(15)).foregroundStyle(Ink.ink2) }
                        if !w["status"].str.isEmpty { Text(w["status"].str).font(Face.sans(13)).foregroundStyle(Ink.faint) }
                        let today = w["today"]
                        if !today.isNull { Text("Today: \(today["runs"].int ?? 0) run\(today["runs"].int == 1 ? "" : "s") · \(usd(today["cost"].double ?? 0, estimated: false))").font(Face.sans(13)).foregroundStyle(Ink.faint) }
                        ForEach(Array(w["recent"].array.prefix(3).enumerated()), id: \.offset) { _, r in
                            Button {
                                if !r["task"].str.isEmpty { app.open(.task(r["task"].str)) }
                            } label: {
                                Text("• \(r["subject"].string ?? r["summary"].str) · \(ago(parseTime(r["when"].str)))").font(Face.sans(13)).foregroundStyle(Ink.muted).lineLimit(1)
                            }.buttonStyle(.plain)
                        }
                        HStack {
                            if conn.has("workflow.pause") {
                                Button(paused ? "Resume" : "Pause") { Task { await act("workflow.pause", ["id": w["id"], "paused": .bool(!paused)]) } }.buttonStyle(PillButton())
                            }
                            if conn.has("workflow.check") && !d["source"].isNull {
                                Button("Check now") { Task { await act("workflow.check", ["id": w["id"]]) } }.buttonStyle(PillButton())
                            }
                        }
                    }
                }
            }
            .padding(16)
        }
        .refreshable { await load() }
        .background(Ink.bg)
        .toolbar(.hidden, for: .navigationBar)
        .task { await load() }
    }

    private func load() async {
        defer { loading = false }
        do { list = try await conn.call("workflow.list").array } catch { self.error = "Could not read the workflows: \(error.localizedDescription)" }
    }

    private func act(_ method: String, _ params: JSON) async {
        do {
            _ = try await conn.call(method, params)
            await load()
        } catch { self.error = error.localizedDescription }
    }
}

// SearchView searches the conversations of a task's project, as the
// console's search does (ADR 51): pick a task, type words, open a match.
struct SearchView: View {
    @Environment(AppModel.self) private var app
    let desk: Desk
    @State private var query = ""
    @State private var task = ""
    @State private var earlier = true
    @State private var result: JSON = .null
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                PageHeader(title: "Search", lede: "Search a task's conversation, or the earlier tasks of its folder.")
                Picker("Task", selection: $task) {
                    ForEach(desk.all) { s in Text(oneLine(s.title, 50)).tag(s.id) }
                }
                .pickerStyle(.menu)
                Toggle("Earlier tasks of its folder too", isOn: $earlier).font(Face.sans(15))
                HStack {
                    TextField("Words to find", text: $query).font(Face.sans(17)).textInputAutocapitalization(.never).padding(12)
                        .background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.lineInput))
                        .onSubmit { Task { await search() } }
                    Button("Search") { Task { await search() } }.buttonStyle(PillButton(kind: .accent)).disabled(query.isEmpty || task.isEmpty || busy)
                }
                if let error { Banner(text: error, bad: true) { self.error = nil } }
                if busy { ProgressView() }
                if !result.isNull {
                    Text("\(result["tasks"].array.count) task\(result["tasks"].array.count == 1 ? "" : "s") · searched \(result["searched_events"].int ?? 0) records").font(Face.sans(13)).foregroundStyle(Ink.faint)
                    ForEach(Array(result["tasks"].array.enumerated()), id: \.offset) { _, t in
                        Card {
                            Button { app.open(.task(t["id"].str)) } label: { Text(t["title"].string ?? t["id"].str).font(Face.sans(17, .semibold)).foregroundStyle(Ink.ink).multilineTextAlignment(.leading) }.buttonStyle(.plain)
                            ForEach(Array(t["turns"].array.enumerated()), id: \.offset) { _, turn in
                                Text(turn["heading"].str).font(Face.sans(13, .semibold)).foregroundStyle(Ink.faint)
                                ForEach(Array(turn["matches"].array.enumerated()), id: \.offset) { _, m in
                                    VStack(alignment: .leading, spacing: 2) {
                                        ForEach(Array(m["lines"].array.enumerated()), id: \.offset) { _, l in
                                            Text(l["text"].str).font(Face.sans(14)).foregroundStyle(Ink.ink2)
                                        }
                                    }
                                    .padding(.leading, 8)
                                }
                            }
                        }
                    }
                }
            }
            .padding(16)
        }
        .background(Ink.bg)
        .toolbar(.hidden, for: .navigationBar)
        .onAppear { if task.isEmpty { task = desk.all.first?.id ?? "" } }
    }

    private func search() async {
        busy = true
        defer { busy = false }
        do {
            result = try await desk.conn.call("conversation.search", ["id": .string(task), "query": .string(query), "scope": .string(earlier ? "earlier" : "conversation")])
            error = nil
        } catch { self.error = error.localizedDescription }
    }
}

// HostsView lists the consoles this phone has paired with: switch between
// them, pair another, or forget one.
struct HostsView: View {
    @Environment(AppModel.self) private var app
    @State private var pairing = false
    @State private var forgetting: Host?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                PageHeader(title: "Hosts", lede: "The nodwyn consoles this phone is paired with.")
                ForEach(app.hosts.hosts) { h in
                    Card {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(h.label).font(Face.sans(17, .semibold)).foregroundStyle(Ink.ink)
                                Text(h.name.isEmpty ? Pairing.originString(h.origin) : "\(Pairing.originString(h.origin)) · as \(h.name)").font(Face.sans(13)).foregroundStyle(Ink.faint)
                            }
                            Spacer()
                            if app.conn?.host.id == h.id { Text("shown").font(Face.sans(12, .semibold)).foregroundStyle(Ink.ok) }
                        }
                        HStack {
                            if app.conn?.host.id != h.id { Button("Show") { app.connect(h) }.buttonStyle(PillButton()) } else { Button("Reconnect") { app.connect(h) }.buttonStyle(PillButton()) }
                            Button("Forget…") { forgetting = h }.buttonStyle(PillButton(kind: .danger))
                        }
                    }
                }
                Button { pairing = true } label: { Label("Pair with another console", systemImage: "plus") }.buttonStyle(PillButton(kind: .accent, big: true))
            }
            .padding(16)
        }
        .background(Ink.bg)
        .toolbar(.hidden, for: .navigationBar)
        .sheet(isPresented: $pairing) { PairView(cancel: { pairing = false }).environment(app) }
        .confirmationDialog("Forget this console on this phone? It still lists the device until you revoke it there, in Settings › Keys & devices or with nodwyn devices revoke.", isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }), titleVisibility: .visible) {
            Button("Forget", role: .destructive) { if let h = forgetting { app.forget(h) } }
        }
    }
}
