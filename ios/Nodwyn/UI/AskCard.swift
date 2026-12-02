import SwiftUI

private let verbs = ["fs-write": "Write", "fs-edit": "Edit", "shell-exec": "Run", "http-get": "Fetch", "http-post": "Send"]

// PromptSummary is what a list says about a waiting question (prompts.js,
// summary): a kind a person recognises, the tool, and a short title.
struct PromptSummary {
    var kind: String
    var tool: String
    var title: String
    var mcp = false

    init(_ event: JSON) {
        let p = event["payload"]
        switch event["kind"].str {
        case "prompt.secret":
            self.init(kind: "Credential", tool: p["Class"].str, title: "Add the \(p["Class"].str) credential")
            return
        case "prompt.choice":
            self.init(kind: "Setting", tool: "", title: p["Title"].str)
            return
        case "prompt.checkpoint":
            let c = p["Checkpoint"]
            self.init(kind: "Budget", tool: c["dimension"].str, title: "Keep going past the \(dimensionWord(c["dimension"].str)) limit?")
            return
        default: break
        }
        let prompt = p["Prompt"]
        let prim = prompt["Prim"].str
        let kind = prompt["Security"].bool ? "Security" : "Approval"
        if isMCP(prim) {
            let tool = prim.components(separatedBy: "__").dropFirst().joined(separator: "__").replacingOccurrences(of: #"[_-]+"#, with: " ", options: .regularExpression)
            self.init(kind: kind, tool: toolLabel(prim), title: tool.prefix(1).uppercased() + tool.dropFirst(), mcp: true)
            return
        }
        var title = prim.isEmpty ? "An operation" : prim
        let verb = verbs[prim]
        if prim == "attach image" { title = "Send the image \(oneLine(prompt["Args"].str, 50)) to the model?" } else if !prompt["Path"].str.isEmpty { title = "\(verb ?? "Write") \(basename(prompt["Path"].str))" } else if !prompt["Argv"].array.isEmpty { title = "Run \(oneLine(prompt["Argv"].array.map(\.str).joined(separator: " "), 60))" } else if !prompt["Egress"]["Host"].str.isEmpty { title = "Send to \(prompt["Egress"]["Host"].str)" } else if let verb { title = "\(verb) \(oneLine(prompt["Args"].str, 50))" }
        self.init(kind: kind, tool: prim, title: title)
    }

    init(kind: String, tool: String, title: String, mcp: Bool = false) {
        self.kind = kind
        self.tool = tool
        self.title = title
        self.mcp = mcp
    }
}

func dimensionWord(_ name: String) -> String {
    ["tool_calls": "tool-call", "tokens": "token", "actions": "action", "wall": "time", "cost": "spend"][name] ?? name
}

private func positionWords(_ value: String) -> String {
    if value.isEmpty { return "an unspecified position" }
    let parts = value.split(separator: ":", maxSplits: 1).map(String.init)
    let name = parts.count > 1 ? parts[1] : ""
    switch parts[0] {
    case "header": return "the \(name.isEmpty ? "request" : name) header"
    case "query": return "the \(name) query parameter"
    case "env": return "the \(name) environment variable"
    default: return value
    }
}

// AskCard draws one waiting question as the console's inline approval
// (prompts.js, askCard). It only offers answers; the daemon checks the live
// prompt id, applies the answer and records who gave it.
struct AskCard: View {
    let event: JSON
    let methods: Set<String>
    let since: Date?
    let who: String
    let reply: (String, JSON) -> Void
    @State private var secret = ""
    @State private var budget = ""
    @State private var showAll = false

    private var p: JSON { event["payload"] }
    private var kind: String { event["kind"].str }
    private var enabled: Bool { methods.contains(kind == "prompt.secret" ? "session.secret" : "session.answer") }

    var body: some View {
        let s = PromptSummary(event)
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Eyebrow("Needs your answer", color: Ink.warnInk)
                if !s.tool.isEmpty { Tag(text: s.tool) }
                if s.kind == "Security" { Text("security").font(Face.sans(12, .semibold)).foregroundStyle(Ink.bad) }
                Spacer()
                if let since { Text("asked \(ago(since))").font(Face.sans(13)).foregroundStyle(Ink.faint) }
            }
            content(s)
            fine(s)
        }
        .padding(18)
        .background(Ink.warnBg, in: RoundedRectangle(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(Ink.warnLineStrong, lineWidth: 1))
    }

    @ViewBuilder
    private func content(_ s: PromptSummary) -> some View {
        switch kind {
        case "prompt.confirm": confirm(s)
        case "prompt.secret":
            Text(s.title).font(Face.sans(20, .semibold)).foregroundStyle(Ink.ink)
            Text("Stored encrypted in the keychain. Only an opaque handle reaches the model's code; the value is never shown or logged.").font(Face.sans(14)).foregroundStyle(Ink.muted)
            if enabled {
                SecureField("Value", text: $secret).textContentType(.password).autocorrectionDisabled().textInputAutocapitalization(.never)
                    .font(Face.mono(15)).padding(12).background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                    .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.lineInput))
                Button("Store credential") {
                    let value = secret
                    secret = ""
                    reply("session.secret", ["secret": .string(value)])
                }.buttonStyle(PillButton(kind: .accent, big: true)).disabled(secret.isEmpty)
                Button("Decline") { reply("session.secret", ["secret": ""]) }.buttonStyle(PillButton(kind: .danger, big: true))
            }
        case "prompt.choice":
            Text(p["Title"].str).font(Face.sans(20, .semibold)).foregroundStyle(Ink.ink)
            reasons(p["Reasons"])
            if enabled {
                let here = methods.contains("settings.docs.write")
                ForEach(Array(p["Choices"].array.enumerated()), id: \.offset) { i, o in
                    if !o["Local"].bool || here {
                        Button(o["Label"].str) { reply("session.answer", ["reply": o["Key"]]) }
                            .buttonStyle(PillButton(kind: i == 0 ? .accent : o["Key"].str == "deny" ? .danger : .plain, big: true))
                    }
                }
            }
        case "prompt.checkpoint":
            let c = p["Checkpoint"]
            Text(s.title).font(Face.sans(20, .semibold)).foregroundStyle(Ink.ink)
            Text("Used \(amount(c, c["used"])) of a soft limit of \(amount(c, c["limit"]["soft"])); the hard limit is \(amount(c, c["limit"]["hard"])). More budget grants no new permission.").font(Face.sans(14)).foregroundStyle(Ink.muted)
            if enabled {
                Button("Keep going") { reply("session.answer", ["reply": "y"]) }.buttonStyle(PillButton(kind: .accent, big: true))
                HStack {
                    TextField(c["dimension"].str == "wall" ? "e.g. 30m" : c["dimension"].str == "cost" ? "dollars, e.g. 2.50" : "a new soft limit", text: $budget)
                        .font(Face.sans(15)).padding(10).background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                    Button("Apply") { reply("session.answer", ["reply": .string(budget)]) }.buttonStyle(PillButton()).disabled(budget.isEmpty)
                }
                Button("Stop here") { reply("session.answer", ["reply": "n"]) }.buttonStyle(PillButton(kind: .danger, big: true))
            }
        default:
            Text(s.title).font(Face.sans(20, .semibold))
        }
    }

    private func amount(_ c: JSON, _ v: JSON) -> String {
        let n = v.double ?? 0
        switch c["dimension"].str {
        case "wall": return "\(Int((n / 6e10).rounded())) min"
        case "cost": return usd(n / 1e6, estimated: false)
        default: return v.str
        }
    }

    @ViewBuilder
    private func confirm(_ s: PromptSummary) -> some View {
        let prompt = p["Prompt"]
        let options = p["Options"]
        Group {
            if !prompt["Path"].str.isEmpty {
                (Text("\(verbs[prompt["Prim"].str] ?? "Write") ").font(Face.sans(22, .semibold)) + Text(prompt["Path"].str).font(Face.mono(20, .medium)))
            } else if !prompt["Argv"].array.isEmpty {
                (Text("Run ").font(Face.sans(22, .semibold)) + Text(prompt["Argv"].array.map(\.str).joined(separator: " ")).font(Face.mono(20, .medium)))
            } else {
                Text(s.title).font(Face.sans(22, .semibold))
            }
        }
        .foregroundStyle(Ink.ink)
        reasons(prompt["Reasons"])
        if prompt["Security"].bool {
            Text("Security confirmation: this answer applies to this call only.").font(Face.sans(14, .medium)).foregroundStyle(Ink.bad)
        }
        let egress = prompt["Egress"]
        if !egress.isNull {
            facts([("Sends to", [egress["Host"].string ?? "an unspecified destination", egress["Method"].str.isEmpty ? "" : " · \(egress["Method"].str)"].joined()),
                   ("Credential", "\(egress["Class"].string ?? "unnamed") added as \(positionWords(egress["Position"].str)); the model never sees it")]
                + (egress["Scopes"].array.isEmpty ? [] : [("Scopes", egress["Scopes"].array.map(\.str).joined(separator: " "))]))
        }
        let shown = !prompt["Path"].str.isEmpty || prompt["Prim"].str == "attach image" ? "" : (prompt["Detail"].str.isEmpty ? prompt["Args"].str : prompt["Detail"].str)
        if !prompt["Path"].str.isEmpty && !prompt["Detail"].str.isEmpty {
            DiffView(detail: prompt["Detail"].str, label: prompt["Path"].str)
        } else if !shown.isEmpty {
            let long = shown.count > 600
            Text(long && !showAll ? String(shown.prefix(600)) + "…" : shown).font(Face.mono(14)).foregroundStyle(Ink.ink2).textSelection(.enabled)
                .padding(12).frame(maxWidth: .infinity, alignment: .leading)
                .background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.line))
            if long && !showAll { Button("Show all of it") { showAll = true }.buttonStyle(PillButton(kind: .ghost)) }
        }
        let binding = prompt["Binding"]
        if !binding.isNull && options["binding"].bool {
            facts([("Save as", "\(binding["Class"].str) → \(binding["Dest"].str) · \(binding["Methods"].array.map(\.str).joined(separator: ", ")) · \(binding["Positions"].array.map(\.str).joined(separator: ", "))")])
        }
        if enabled {
            Button("Allow once") { reply("session.answer", ["reply": "y"]) }.buttonStyle(PillButton(kind: .accent, big: true))
            if options["turn"].bool && methods.contains("session.approval.create") {
                Button("For this turn") { reply("session.approval.create", ["scope": "turn"]) }.buttonStyle(PillButton(big: true))
            }
            if options["session"].bool && methods.contains("session.approval.create") {
                Button { reply("session.approval.create", ["scope": "session"]) } label: {
                    Text("Always under ").font(Face.sans(17, .medium)) + Text(options["target"].str).font(Face.mono(16, .medium))
                }.buttonStyle(PillButton(big: true))
            }
            if options["binding"].bool && !binding.isNull && methods.contains("session.binding.create") {
                Button("Save this binding and allow") { reply("session.binding.create", [:]) }.buttonStyle(PillButton(big: true))
            }
            Button("Deny") { reply("session.answer", ["reply": "n"]) }.buttonStyle(PillButton(kind: .danger, big: true))
        }
    }

    @ViewBuilder
    private func reasons(_ list: JSON) -> some View {
        if !list.array.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(list.array.enumerated()), id: \.offset) { _, r in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text("•").foregroundStyle(Ink.faint)
                        Text(r.str).font(Face.sans(15)).foregroundStyle(Ink.ink2)
                    }
                }
            }
        }
    }

    private func facts(_ rows: [(String, String)]) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                VStack(alignment: .leading, spacing: 1) {
                    Text(row.0).font(Face.sans(12, .semibold)).foregroundStyle(Ink.faint)
                    Text(row.1).font(Face.sans(14)).foregroundStyle(Ink.ink2)
                }
            }
        }
    }

    @ViewBuilder
    private func fine(_ s: PromptSummary) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if kind == "prompt.confirm" && enabled {
                let o = p["Options"]
                if o["turn"].bool && methods.contains("session.approval.create") { fineLine("For this turn covers ordinary file writes until this turn ends. Protected paths and security confirmations still ask.") }
                if o["session"].bool && methods.contains("session.approval.create") { fineLine("Always covers the \(o["kind"].str) prefix \(o["target"].str) until this task is closed.") }
                if o["binding"].bool { fineLine("The binding is kept beyond this task and allows this call. Other checks still apply.") }
                if !o["turn"].bool && !o["session"].bool && !o["binding"].bool { fineLine(p["Prompt"]["Security"].bool ? "Security confirmations are answered one call at a time." : "No standing answer is offered for this call: it asks every time.") }
            }
            if kind == "prompt.choice" && enabled {
                ForEach(Array(p["Choices"].array.enumerated()), id: \.offset) { _, o in
                    if !o["Local"].bool || methods.contains("settings.docs.write") { fineLine("\(o["Label"].str): \(o["Detail"].str)") }
                }
                let local = p["Choices"].array.filter { $0["Local"].bool }.map { $0["Label"].str }
                if !methods.contains("settings.docs.write") && !local.isEmpty { fineLine("\(local.joined(separator: ", ")) can be chosen only on the computer nodwyn runs on.") }
            }
            if kind == "prompt.secret" && !enabled && methods.contains("session.answer") {
                fineLine("A key is typed on the computer nodwyn runs on: answer this there.")
            }
            if enabled {
                fineLine("Answer here, in the terminal or on your phone. Each answer is logged with who gave it\(who.isEmpty ? "" : " (this one as \(who))").")
            } else if !methods.contains("session.answer") {
                fineLine("This view is read-only: answer in the terminal client or an interactive view.")
            }
        }
    }

    private func fineLine(_ s: String) -> some View {
        Text(s).font(Face.sans(14)).foregroundStyle(Ink.faint).fixedSize(horizontal: false, vertical: true)
    }
}

// DiffView is a unified diff as the console's preview draws it: line
// numbers of the new file, signs, and added and removed lines tinted.
struct DiffView: View {
    var detail: String
    var label: String

    struct Row { var kind: String; var n: String; var sign: String; var text: String }

    static func rows(_ detail: String) -> [Row] {
        var rows: [Row] = []
        var old = 0, new = 0, inHunk = false
        for line in detail.components(separatedBy: "\n") {
            if !inHunk && (line.hasPrefix("---") || line.hasPrefix("+++")) { continue }
            if let m = line.wholeMatch(of: /@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)/) {
                inHunk = true
                old = Int(m.output.1) ?? 0
                new = Int(m.output.2) ?? 0
                let rest = String(m.output.3).trimmingCharacters(in: .whitespaces)
                rows.append(Row(kind: "hunk", n: "", sign: "", text: rest.isEmpty ? "⋯" : rest))
            } else if line.hasPrefix("+") {
                rows.append(Row(kind: "add", n: String(new), sign: "+", text: String(line.dropFirst())))
                new += 1
            } else if line.hasPrefix("-") {
                rows.append(Row(kind: "del", n: String(old), sign: "−", text: String(line.dropFirst())))
                old += 1
            } else if line.hasPrefix("\\") {
                continue
            } else if inHunk && line.hasPrefix(" ") {
                rows.append(Row(kind: "ctx", n: new > 0 ? String(new) : "", sign: "", text: String(line.dropFirst())))
                new += 1
                old += 1
            } else if !line.isEmpty {
                rows.append(Row(kind: "ctx", n: "", sign: "", text: line))
            }
        }
        return rows
    }

    var body: some View {
        let stats = diffStats(detail)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(label).font(Face.mono(13, .medium)).foregroundStyle(Ink.ink2).lineLimit(1).truncationMode(.middle)
                Spacer()
                Text("+\(stats.plus)").font(Face.mono(13)).foregroundStyle(Ink.ok)
                Text("−\(stats.minus)").font(Face.mono(13)).foregroundStyle(Ink.bad)
            }
            .padding(10)
            Divider()
            ScrollView(.horizontal, showsIndicators: false) {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(Self.rows(detail).enumerated()), id: \.offset) { _, row in
                        HStack(spacing: 6) {
                            Text(row.n).font(Face.mono(12)).foregroundStyle(Ink.faint).frame(width: 34, alignment: .trailing)
                            Text(row.sign).font(Face.mono(13)).frame(width: 10)
                            Text(row.text.isEmpty ? " " : row.text).font(Face.mono(13)).fixedSize()
                        }
                        .foregroundStyle(row.kind == "add" ? Ink.addInk : row.kind == "del" ? Ink.delInk : row.kind == "hunk" ? Ink.faint : Ink.ink2)
                        .padding(.vertical, 1)
                        .padding(.trailing, 10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(row.kind == "add" ? Ink.addBg : row.kind == "del" ? Ink.delBg : .clear)
                    }
                }
                .padding(.vertical, 6)
            }
        }
        .background(Ink.codeBg, in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.line))
        .clipShape(RoundedRectangle(cornerRadius: 10))
    }
}
