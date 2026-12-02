import SwiftUI

// SettingsView is the console's Settings on a phone: this device and its
// passkey, the keychain, the default model, approvals, the judge, the
// timeouts and the paired devices. A setting is offered for change when the
// bridge lets this device change it (ADR 30); a change the bridge holds
// back for a touch of the passkey asks for it (Connection.confirmTouch). Each
// change is saved on its own, at once, as a settings.write of one value; the
// daemon judges it and answers with the settings after it.
struct SettingsView: View {
    @Environment(AppModel.self) private var app
    let desk: Desk
    @State private var error: String?
    @State private var saved: String?
    @State private var busy = false
    @State private var passphrase = ""
    @State private var devices: [JSON] = []
    @State private var invitation: JSON = .null
    @State private var revoking: String?

    private var conn: Connection { desk.conn }
    private var values: JSON { desk.settings["values"] }
    private var editable: Bool { conn.has("settings.write") }
    private var person: Bool { conn.hello["peer"].str.contains(" passkey:") }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                PageHeader(title: "Settings")
                if let error { Banner(text: error, bad: true) { self.error = nil } }
                if let saved { Banner(text: saved) { self.saved = nil } }
                thisDevice
                keychain
                models
                approvals
                judge
                timeouts
                if conn.has("devices.list") || conn.has("devices.invite") { devicesCard }
                about
            }
            .padding(16)
            .disabled(busy)
        }
        .scrollDismissesKeyboard(.interactively)
        .refreshable { await reload() }
        .background(Ink.bg)
        .toolbar(.hidden, for: .navigationBar)
        .task { await reload() }
    }

    private func reload() async {
        await desk.refreshSetup()
        if conn.has("devices.list"), let list = try? await conn.call("devices.list") { devices = list.array }
    }

    // MARK: This device

    private var thisDevice: some View {
        Card {
            Eyebrow("This device")
            fact("Connected to", conn.who)
            fact("Console", Pairing.originString(conn.host.origin))
            if !conn.host.name.isEmpty { fact("Paired as", conn.host.name) }
            fact("nodwyn", conn.hello["version"].str)
            if conn.host.session {
                hint("This is the computer nodwyn runs on: it changes everything.")
            } else if person {
                hint("Signed in with your passkey: this device chooses models, judges and approvals, and changes setup after a touch of the passkey, once every 15 minutes of changes.")
            } else {
                hint("This device only answers: it reads tasks, starts and steers them and answers their questions. Sign it in with your passkey to choose models and judges and change setup.")
                if conn.host.secure, conn.confirmTouch != nil {
                    Button { Task { await touch() } } label: { Label("Use your passkey", systemImage: "person.badge.key") }
                        .buttonStyle(PillButton(kind: .accent))
                }
            }
        }
    }

    private func touch() async {
        guard let confirm = conn.confirmTouch else { return }
        busy = true
        defer { busy = false }
        do {
            if try await confirm() {
                conn.connect()
                saved = "Signed in with your passkey: this device is yours now."
            } else {
                saved = "Confirmed: setup changes go through for 15 minutes after the last one."
            }
        } catch { self.error = error.localizedDescription }
    }

    // MARK: Keychain

    @ViewBuilder
    private var keychain: some View {
        let k = desk.keychain
        if !k.isNull && k["exists"].bool && !k["unlocked"].bool {
            Card(warn: true) {
                Eyebrow("Keychain", color: Ink.warnInk)
                Text(k["stale"].bool ? "Another process changed the keychain's passphrase: unlock it with the new one." : "The keychain is locked: tasks whose model needs a key wait until it is unlocked.").font(Face.sans(15)).foregroundStyle(Ink.ink2)
                if conn.has("keychain.unlock") {
                    SecureField("Passphrase", text: $passphrase).textContentType(.password).font(Face.sans(16)).padding(12)
                        .background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.lineInput))
                    Button("Unlock") { Task { await unlock() } }.buttonStyle(PillButton(kind: .accent))
                } else {
                    hint("Unlock it on the computer nodwyn runs on, or from a device signed in with your passkey.")
                }
            }
        }
    }

    private func unlock() async {
        busy = true
        defer { busy = false }
        let value = passphrase
        passphrase = ""
        do {
            desk.use(keychain: try await conn.call("keychain.unlock", ["passphrase": .string(value)]))
            saved = "The keychain is unlocked."
            await desk.refreshModels()
        } catch { self.error = error.localizedDescription }
    }

    // MARK: Models

    private var models: some View {
        Card {
            Eyebrow("Models")
            let choices = desk.settings["choices"].array
            if choices.isEmpty { hint("Not shown to this device.") }
            ForEach(Array(choices.enumerated()), id: \.offset) { _, c in
                HStack(alignment: .firstTextBaseline) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(choiceLabel(c)).font(Face.sans(16, .medium)).foregroundStyle(Ink.ink)
                        Text([c["provider"].str, c["host"].str, state(c["name"].str)].filter { !$0.isEmpty }.joined(separator: " · ")).font(Face.sans(13)).foregroundStyle(Ink.faint)
                    }
                    Spacer()
                    if c["default"].bool {
                        Text(c["effort"].str.isEmpty ? "default" : "default · \(effortLabel(c["effort"].str))").font(Face.sans(12, .semibold)).foregroundStyle(Ink.accentLink)
                    } else if conn.has("settings.control.write") {
                        Menu("Make default") {
                            let efforts = c["efforts"].array.compactMap(\.string)
                            if efforts.isEmpty {
                                Button("Make default") { save { try await conn.call("settings.control.write", ["name": c["name"], "effort": ""]) } }
                            } else {
                                ForEach(efforts, id: \.self) { e in
                                    Button(effortLabel(e)) { save { try await conn.call("settings.control.write", ["name": c["name"], "effort": .string(e)]) } }
                                }
                            }
                        }
                        .font(Face.sans(13, .medium))
                    }
                }
            }
            if conn.has("settings.model.write") { hint("Add a provider or a model in the console's Settings › Models.") }
        }
    }

    private func state(_ name: String) -> String {
        guard let m = desk.models.array.first(where: { $0["name"].str == name }) else { return "" }
        let words = ["ready": "ready", "needs_key": "needs a key", "locked": "keychain locked", "unbound": "key not allowed for its host", "unreachable": "not answering"]
        return words[m["state"].str] ?? m["state"].str
    }

    // MARK: Approvals

    private var approvals: some View {
        Card {
            Eyebrow("Approvals")
            choice("Writing files", "approval.writes", [("allow", "Without asking"), ("ask", "Ask me")])
            choice("Running commands", "approval.commands", commandsChoices)
            toggle("Don't ask in tasks", "approval.dont_ask", "Offered in each task, off until switched on there.")
            if !values["notify.desktop"].isNull { toggle("Desktop notices from the daemon", "notify.desktop", "When no nodwyn window is open on its computer.") }
            if !editable { hint("These are the settings tasks start with. This device cannot change them.") }
        }
    }

    // MARK: Judge

    private var judge: some View {
        Card {
            Eyebrow("Judge")
            let judges = desk.settings["judges"].array
            choice("Judge provider", "judge.server", [("", "No judge")] + judges.map { ($0["name"].str, judgeLabel($0)) })
            choice("What the judge sees", "judge.content", [("plan", "The task and plan"), ("full", "Also what calls would send")])
            number("Allows a command at", "judge.approve_threshold", "0.8")
            text("Waits for an answer", "judge.timeout", "10s")
            if judges.isEmpty { hint("No judge is set up: add a Jev or OpenAI provider in the console's Settings › Judge.") }
        }
    }

    private var timeouts: some View {
        Card {
            Eyebrow("Timeouts")
            text("A model reply", "loop.request_timeout", "30m")
            text("A command", "loop.shell_timeout", "10m")
        }
    }

    // MARK: Devices

    private var devicesCard: some View {
        Card {
            Eyebrow("Keys & devices")
            ForEach(Array(devices.enumerated()), id: \.offset) { _, d in
                HStack(alignment: .firstTextBaseline) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(d["name"].str).font(Face.sans(16, .medium)).foregroundStyle(Ink.ink)
                        Text([d["host"].bool ? "linked computer" : "", d["passkey"].str.isEmpty ? (d["owner"].bool ? "owner" : "answers") : "passkey \(d["passkey"].str)", d["last_seen"].str.isEmpty ? "" : "seen \(ago(parseTime(d["last_seen"].str)))"].filter { !$0.isEmpty }.joined(separator: " · "))
                            .font(Face.sans(13)).foregroundStyle(Ink.faint)
                    }
                    Spacer()
                    if conn.has("devices.revoke") && d["name"].str != conn.host.name {
                        Button("Revoke…") { revoking = d["name"].str }.font(Face.sans(13, .medium)).foregroundStyle(Ink.bad)
                    }
                }
            }
            if conn.has("devices.invite") {
                if invitation.isNull {
                    Button("Invite a device") { Task { await invite() } }.buttonStyle(PillButton())
                } else {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(invitation["code"].string ?? invitation["invite"].str).font(Face.mono(20, .medium)).foregroundStyle(Ink.ink).textSelection(.enabled)
                        let link = "\(Pairing.originString(conn.host.origin))/#invite=\(invitation["code"].string ?? invitation["invite"].str)"
                        ShareLink(item: link) { Label("Share the invitation link", systemImage: "square.and.arrow.up") }
                        hint(person ? "Good once, for ten minutes. Over https it can also make a passkey on the device that uses it." : "Good once, for ten minutes. It lets in a device that only answers.")
                    }
                }
            }
        }
        .confirmationDialog("Revoke \(revoking ?? "")? It can no longer reach nodwyn; its open console closes within seconds.", isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), titleVisibility: .visible) {
            Button("Revoke", role: .destructive) {
                let name = revoking ?? ""
                Task {
                    await act { _ = try await conn.call("devices.revoke", ["name": .string(name)]) }
                    await reload()
                }
            }
        }
    }

    private func invite() async {
        await act { invitation = try await conn.call("devices.invite", ["passkey": .bool(person)]) }
    }

    private var about: some View {
        Card {
            Eyebrow("About")
            Text("nodwyn for iPhone \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "") (\(Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? ""))").font(Face.sans(14)).foregroundStyle(Ink.ink2)
            hint("Typefaces: Newsreader, Instrument Sans and Nodwyn Console Mono (a subset of IBM Plex Mono), under the SIL Open Font License 1.1.")
        }
    }

    // MARK: Fields

    private func fact(_ label: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label).font(Face.sans(14)).foregroundStyle(Ink.faint)
            Spacer()
            Text(value).font(Face.sans(15)).foregroundStyle(Ink.ink2).multilineTextAlignment(.trailing)
        }
    }

    private func hint(_ s: String) -> some View {
        Text(s).font(Face.sans(13)).foregroundStyle(Ink.faint).fixedSize(horizontal: false, vertical: true)
    }

    private func current(_ key: String) -> JSON { values[key]["value"] }

    private func choice(_ label: String, _ key: String, _ options: [(String, String)]) -> some View {
        let value = current(key).str
        let shown = options.first { $0.0 == value }?.1 ?? (value.isEmpty ? "—" : value)
        return HStack(alignment: .firstTextBaseline) {
            Text(label).font(Face.sans(14)).foregroundStyle(Ink.faint)
            Spacer()
            if editable {
                Menu {
                    ForEach(options, id: \.0) { o in
                        Button(o.0 == values[key]["default"].str ? "\(o.1) (default)" : o.1) { write(key, .string(o.0)) }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(shown).font(Face.sans(15)).foregroundStyle(Ink.ink)
                        Image(systemName: "chevron.up.chevron.down").font(.system(size: 10, weight: .semibold)).foregroundStyle(Ink.faint)
                    }
                }
            } else {
                Text(shown).font(Face.sans(15)).foregroundStyle(Ink.ink2)
            }
        }
    }

    private func toggle(_ label: String, _ key: String, _ hintText: String) -> some View {
        Toggle(isOn: Binding(get: { current(key).bool }, set: { write(key, .bool($0)) })) {
            VStack(alignment: .leading, spacing: 2) {
                Text(label).font(Face.sans(14)).foregroundStyle(Ink.ink2)
                Text(hintText).font(Face.sans(12)).foregroundStyle(Ink.faint)
            }
        }
        .disabled(!editable)
    }

    private func text(_ label: String, _ key: String, _ placeholder: String) -> some View {
        SettingField(label: label, value: current(key).str, placeholder: placeholder, editable: editable) { typed in
            write(key, typed.isEmpty ? .null : .string(typed))
        }
    }

    private func number(_ label: String, _ key: String, _ placeholder: String) -> some View {
        SettingField(label: label, value: current(key).str, placeholder: placeholder, editable: editable) { typed in
            if typed.isEmpty { write(key, .null) } else if let d = Double(typed) { write(key, .number(d)) } else { error = "\(label) takes a number." }
        }
    }

    private func write(_ key: String, _ value: JSON) {
        save { try await conn.call("settings.write", ["set": .object([key: value])]) }
    }

    // save runs a change and takes the settings it answers with.
    private func save(_ work: @escaping () async throws -> JSON) {
        busy = true
        Task {
            defer { busy = false }
            do {
                desk.use(settings: try await work())
                await desk.refreshSetup()
                saved = "Saved. Tasks you start from now on use it; open tasks keep theirs."
                error = nil
            } catch {
                self.error = error.localizedDescription.replacingOccurrences(of: #"^settings\.write: "#, with: "", options: .regularExpression)
            }
        }
    }

    private func act(_ work: () async throws -> Void) async {
        busy = true
        defer { busy = false }
        do { try await work() } catch { self.error = error.localizedDescription }
    }
}

// SettingField is a value typed in and saved when the person is done with
// it: its text is its own until then, so a keystroke redraws the field only.
struct SettingField: View {
    let label: String
    let value: String
    let placeholder: String
    let editable: Bool
    let commit: (String) -> Void
    @State private var typed = ""
    @FocusState private var focused: Bool

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label).font(Face.sans(14)).foregroundStyle(Ink.faint)
            Spacer()
            TextField(placeholder, text: $typed)
                .font(Face.sans(15))
                .multilineTextAlignment(.trailing)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .focused($focused)
                .frame(maxWidth: 140)
                .disabled(!editable)
                .onSubmit { if typed != value { commit(typed.trimmingCharacters(in: .whitespaces)) } }
        }
        .onAppear { typed = value }
        .onChange(of: value) { _, now in if !focused { typed = now } }
    }
}
