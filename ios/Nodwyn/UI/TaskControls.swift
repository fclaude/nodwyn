import SwiftUI

// TaskControls is the task's panel of choices, as the console's task page
// has them: the model and effort its next message asks, its judge, who
// answers its commands, Don't ask, and its limits. Each is offered when the
// bridge lets this device make it (ADR 30); the daemon judges every choice
// again and the panel is drawn from what it says afterwards.
struct TaskControls: View {
    let model: TaskModel
    let desk: Desk
    @State private var busy = false
    @State private var editingLimits = false

    private var conn: Connection { desk.conn }
    private var info: JSON { model.info }
    private var choices: [JSON] { desk.settings["choices"].array }
    private var judges: [JSON] { desk.settings["judges"].array }

    var body: some View {
        if model.open && !info.isNull {
            Card {
                Eyebrow("This task")
                if conn.has("session.model.set") && !choices.isEmpty { row("Model", modelValue) { modelMenu } } else { fact("Model", modelValue) }
                if !info["model"]["notice"].str.isEmpty { note(info["model"]["notice"].str) }
                if !info["model"]["unavailable"].isNull { note("The model this task was on is no longer offered: choose one before the next message.") }
                if conn.has("session.judge.set") { row("Judge", judgeValue) { judgeMenu } } else { fact("Judge", judgeValue) }
                if conn.has("session.commands.set") {
                    row("Approvals", commandsValue) {
                        ForEach(commandsChoices, id: \.0) { c in
                            Button(c.1) { set("session.commands.set", ["commands": .string(c.0)]) }
                        }
                    }
                } else { fact("Approvals", commandsValue) }
                if conn.has("session.approve_all") && (info["approve_all_offered"].bool || info["approve_all"].bool) {
                    Toggle(isOn: Binding(get: { info["approve_all"].bool }, set: { on in set("session.approve_all", ["on": .bool(on)]) })) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Don't ask").font(Face.sans(15, .medium)).foregroundStyle(Ink.ink2)
                            Text("Writes and commands a standing answer could cover go ahead without asking; security questions still ask.").font(Face.sans(12)).foregroundStyle(Ink.faint)
                        }
                    }
                    .disabled(busy)
                }
                HStack(alignment: .firstTextBaseline) {
                    Text("Limits").font(Face.sans(13)).foregroundStyle(Ink.faint).frame(width: 84, alignment: .leading)
                    let text = limitsText(info["limits"])
                    Text(text == "none" ? "None: turns run as long as they need" : text).font(Face.sans(14)).foregroundStyle(Ink.ink2)
                    Spacer()
                    if conn.has("session.limits.set") { Button("Change") { editingLimits = true }.font(Face.sans(14, .medium)) }
                }
            }
            .disabled(busy)
            .sheet(isPresented: $editingLimits) { LimitsEditor(limits: info["limits"]) { next in set("session.limits.set", ["limits": next]) } }
        }
    }

    private func row<Content: View>(_ label: String, _ value: String, @ViewBuilder menu: () -> Content) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label).font(Face.sans(13)).foregroundStyle(Ink.faint).frame(width: 84, alignment: .leading)
            Menu { menu() } label: {
                HStack(spacing: 4) {
                    Text(value).font(Face.sans(15)).foregroundStyle(Ink.ink).lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down").font(.system(size: 10, weight: .semibold)).foregroundStyle(Ink.faint)
                }
            }
            Spacer()
        }
    }

    private func fact(_ label: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label).font(Face.sans(13)).foregroundStyle(Ink.faint).frame(width: 84, alignment: .leading)
            Text(value).font(Face.sans(15)).foregroundStyle(Ink.ink2).lineLimit(2)
            Spacer()
        }
    }

    private func note(_ text: String) -> some View {
        Text(text).font(Face.sans(13)).foregroundStyle(Ink.warnInk)
    }

    private var modelValue: String {
        let m = info["model"]
        var name = m["name"].str == "control" || m["name"].str.isEmpty ? m["model"].str : m["name"].str
        if !m["effort"].str.isEmpty { name += " · \(effortLabel(m["effort"].str))" }
        let q = m["queued"]
        if !q.isNull {
            let next = q["name"].str == "control" || q["name"].str.isEmpty ? q["model"].str : q["name"].str
            name += " → \(next)\(q["effort"].str.isEmpty ? "" : " · \(effortLabel(q["effort"].str))") next"
        }
        return name.isEmpty ? "—" : name
    }

    @ViewBuilder
    private var modelMenu: some View {
        ForEach(Array(choices.enumerated()), id: \.offset) { _, c in
            let efforts = c["efforts"].array.compactMap(\.string)
            if efforts.isEmpty {
                Button(choiceLabel(c)) { set("session.model.set", ["name": c["name"]]) }
            } else {
                Menu(choiceLabel(c)) {
                    ForEach(efforts, id: \.self) { e in
                        Button(e == c["effort"].str ? "\(effortLabel(e)) (default)" : effortLabel(e)) { set("session.model.set", ["name": c["name"], "effort": .string(e)]) }
                    }
                }
            }
        }
    }

    private var judgeValue: String {
        let j = info["judge"]
        if j["server"].str.isEmpty { return "No judge" }
        var s = j["server"].str
        if !j["model"].str.isEmpty { s += " · \(j["model"].str)" }
        if !j["available"].bool && !j["why"].str.isEmpty { s += " (\(j["why"].str))" }
        return s
    }

    @ViewBuilder
    private var judgeMenu: some View {
        ForEach(Array(judges.enumerated()), id: \.offset) { _, j in
            Button(judgeLabel(j)) { set("session.judge.set", ["judge": j["name"]]) }
        }
        Button("No judge") { set("session.judge.set", ["judge": ""]) }
    }

    private var commandsValue: String {
        let a = info["answering"]
        let key = a["commands"].string ?? desk.settings["values"]["approval.commands"]["value"].string ?? "judge"
        let label = commandsChoices.first { $0.0 == key }?.1 ?? key
        return a["actor"].str.isEmpty ? "\(label) (Settings)" : label
    }

    private func set(_ method: String, _ params: JSON) {
        busy = true
        Task {
            _ = await model.act(method, params)
            await model.loadInfo()
            busy = false
        }
    }
}

// LimitsEditor changes a task's own limits (ADR 49, amended 2026-10-27):
// each a turn's but spend, which is the whole task's. An empty field is no
// limit. A device that only answers may add or lower one; the daemon says
// so when it refuses.
struct LimitsEditor: View {
    let limits: JSON
    let save: (JSON) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var calls = ""
    @State private var actions = ""
    @State private var tokens = ""
    @State private var time = ""
    @State private var cost = ""
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                Section(footer: Text("Empty is no limit. A turn stops at a limit without asking.")) {
                    field("Tool calls a turn", $calls, "200")
                    field("Writes and commands a turn", $actions, "50")
                    field("Tokens a turn", $tokens, "2000000")
                    field("Time a turn", $time, "1h30m, 45m, 90s")
                    field("Spend for the task, US dollars", $cost, "5.00")
                }
                if let error { Text(error).foregroundStyle(Ink.bad) }
            }
            .navigationTitle("Limits")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) { Button("Save") { submit() } }
            }
        }
        .onAppear {
            calls = limits["tool_calls"].int.map(String.init) ?? ""
            actions = limits["actions"].int.map(String.init) ?? ""
            tokens = limits["tokens"].int.map(String.init) ?? ""
            time = limits["wall_ns"].double.map { duration(Int(($0 / 1e9).rounded())) } ?? ""
            cost = limits["cost"].double.map { String(format: "%.2f", $0) } ?? ""
        }
    }

    private func field(_ label: String, _ text: Binding<String>, _ hint: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label).font(Face.sans(13)).foregroundStyle(Ink.faint)
            TextField(hint, text: text).keyboardType(label.hasPrefix("Time") ? .default : .decimalPad).textInputAutocapitalization(.never).autocorrectionDisabled()
        }
    }

    private func duration(_ seconds: Int) -> String {
        let (h, m, s) = (seconds / 3600, (seconds % 3600) / 60, seconds % 60)
        return [h > 0 ? "\(h)h" : "", m > 0 ? "\(m)m" : "", s > 0 ? "\(s)s" : ""].joined()
    }

    private func submit() {
        var next: [String: JSON] = [:]
        func whole(_ s: String, _ key: String) throws {
            let t = s.replacingOccurrences(of: ",", with: "").replacingOccurrences(of: " ", with: "")
            if t.isEmpty { return }
            guard let n = Int(t), n > 0 else { throw PairError("\(key) takes a whole number.") }
            next[key] = .number(Double(n))
        }
        do {
            try whole(calls, "tool_calls")
            try whole(actions, "actions")
            try whole(tokens, "tokens")
            let t = time.trimmingCharacters(in: .whitespaces).lowercased()
            if !t.isEmpty {
                var seconds = 0.0
                if let minutes = Double(t) { seconds = minutes * 60 } else {
                    var rest = Substring(t)
                    while !rest.isEmpty {
                        guard let m = rest.prefixMatch(of: /(\d+(?:\.\d+)?)\s*([hms])/) else { throw PairError("Time takes a duration such as 1h30m, 45m or 90s.") }
                        let v = Double(m.output.1) ?? 0
                        seconds += m.output.2 == "h" ? v * 3600 : m.output.2 == "m" ? v * 60 : v
                        rest = rest[m.range.upperBound...].drop { $0 == " " }
                    }
                }
                if seconds > 0 { next["wall_ns"] = .number(seconds * 1e9) }
            }
            let c = cost.replacingOccurrences(of: "$", with: "").trimmingCharacters(in: .whitespaces)
            if !c.isEmpty {
                guard let d = Double(c), d > 0 else { throw PairError("Spend takes dollars, such as 2.50.") }
                next["cost"] = .number(d)
            }
            save(.object(next))
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}
