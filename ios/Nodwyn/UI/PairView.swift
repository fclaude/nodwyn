import SwiftUI

// PairView pairs this phone with a console, as the console's own pairing
// page does: the console's address, then an invitation and a name for this
// device (`nodwyn devices invite`, or Settings › Keys & devices on a paired
// device), or, for a console on this computer's loopback address, the
// pairing code it printed. An invitation link pasted whole fills both.
struct PairView: View {
    @Environment(AppModel.self) private var app
    var cancel: (() -> Void)?

    @State private var address = ""
    @State private var invite = ""
    @State private var device = UIDevice.current.userInterfaceIdiom == .pad ? "ipad" : "iphone"
    @State private var code = ""
    @State private var info: Pairing.Info?
    @State private var origin: URL?
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 22) {
                HStack {
                    Logo(size: 34)
                    Spacer()
                    if let cancel { Button("Cancel", action: cancel).font(Face.sans(16)) }
                }
                .padding(.top, 12)
                Text(origin == nil ? "Connect to your nodwyn" : "Pair this \(UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone")")
                    .font(Face.serif(34)).foregroundStyle(Ink.ink)
                if origin == nil { addressStep } else { pairStep }
                if let error { Banner(text: error, bad: true) { self.error = nil } }
            }
            .padding(20)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Ink.bg.ignoresSafeArea())
    }

    private var addressStep: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("The address of the console nodwyn serves with `nodwyn ui --listen`, as your browser reaches it, or an invitation link.")
                .font(Face.sans(15)).foregroundStyle(Ink.muted)
            field("Console address", text: $address, placeholder: "https://nodwyn.example.net", mono: true)
                .keyboardType(.URL)
                .onSubmit { Task { await lookUp() } }
            Button { Task { await lookUp() } } label: {
                HStack { if busy { ProgressView().tint(.white) }; Text("Continue") }
            }
            .buttonStyle(PillButton(kind: .accent, big: true))
            .disabled(busy || address.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    @ViewBuilder
    private var pairStep: some View {
        let o = origin!
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 8) {
                Image(systemName: o.scheme == "https" ? "lock.fill" : "lock.open").foregroundStyle(o.scheme == "https" ? Ink.ok : Ink.warnDot)
                Text(Pairing.originString(o)).font(Face.mono(14)).foregroundStyle(Ink.ink2)
                Spacer()
                Button("Change") { origin = nil; info = nil }.font(Face.sans(14))
            }
            if o.scheme != "https" && !isLoopback(o) {
                Text("This console speaks plain http: the network carries the sign-in as it is, so use it only over a network that encrypts it, such as a VPN.")
                    .font(Face.sans(14)).foregroundStyle(Ink.warnInk)
            }
            if info?.shared == true {
                Text("Run `nodwyn devices invite` on the computer nodwyn runs on, or invite this device from Settings › Keys & devices on one already paired, and type the invitation here.")
                    .font(Face.sans(15)).foregroundStyle(Ink.muted)
                field("Invitation", text: $invite, placeholder: "XXXXX-XXXXX-XXXXX-XXXXX", mono: true)
                field("Name this device", text: $device, placeholder: "phone", mono: false)
                Text("The console records every answer from this device as it, and lists it in Settings › Keys & devices, where it can be revoked.")
                    .font(Face.sans(13)).foregroundStyle(Ink.faint)
                if info?.passkey == true {
                    Text("With a passkey this device is yours: it chooses models, judges and approvals, and changes nodwyn's setup after a touch of the passkey. Without one it only answers.")
                        .font(Face.sans(13)).foregroundStyle(Ink.faint)
                }
            } else {
                Text("Paste the pairing code nodwyn printed where it was started.")
                    .font(Face.sans(15)).foregroundStyle(Ink.muted)
                // Only a console on this computer's loopback address takes a
                // code, which reaches this app only in a simulator on the
                // same Mac: the field shows what was pasted, as it is long.
                TextField("Pairing code", text: $code).font(Face.mono(15)).textInputAutocapitalization(.never).autocorrectionDisabled().privacySensitive()
                    .padding(12).background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                    .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.lineInput))
            }
            if info?.shared == true && info?.passkey == true {
                Button { Task { await pair(passkey: true) } } label: {
                    HStack { if busy { ProgressView().tint(.white) }; Text("Connect and make a passkey") }
                }
                .buttonStyle(PillButton(kind: .accent, big: true))
                .disabled(busy || invite.isEmpty || device.isEmpty)
                Button("Connect without a passkey") { Task { await pair(passkey: false) } }
                    .buttonStyle(PillButton(big: true))
                    .disabled(busy || invite.isEmpty || device.isEmpty)
            } else {
                Button { Task { await pair(passkey: false) } } label: {
                    HStack { if busy { ProgressView().tint(.white) }; Text("Pair") }
                }
                .buttonStyle(PillButton(kind: .accent, big: true))
                .disabled(busy || (info?.shared == true ? invite.isEmpty || device.isEmpty : code.isEmpty))
            }
            if info?.passkey == true && info?.passkeys == true {
                VStack(alignment: .leading, spacing: 10) {
                    Rectangle().fill(Ink.line).frame(height: 1).padding(.vertical, 6)
                    Text("Already have a passkey for this console? Sign in with it; no invitation is needed.")
                        .font(Face.sans(15)).foregroundStyle(Ink.muted)
                    Button { Task { await signIn() } } label: {
                        Label("Sign in with a passkey", systemImage: "person.badge.key")
                    }
                    .buttonStyle(PillButton(big: true))
                    .disabled(busy || device.isEmpty)
                }
            }
        }
    }

    private func field(_ label: String, text: Binding<String>, placeholder: String, mono: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label).font(Face.sans(13, .semibold)).foregroundStyle(Ink.faint)
            TextField(placeholder, text: text)
                .font(mono ? Face.mono(15) : Face.sans(16))
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                // VoiceOver reads the field by its name, not its example.
                .accessibilityLabel(label)
                .padding(12)
                .background(Ink.surface, in: RoundedRectangle(cornerRadius: 10))
                .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Ink.lineInput))
        }
    }

    private func isLoopback(_ url: URL) -> Bool {
        let h = url.host(percentEncoded: false) ?? ""
        return h == "localhost" || h == "127.0.0.1" || h == "::1"
    }

    private func lookUp() async {
        guard let (o, inv) = Pairing.normalise(address) else {
            error = "That is not an address: type the console's, such as https://nodwyn.example.net."
            return
        }
        busy = true
        defer { busy = false }
        do {
            info = try await Pairing.info(o)
            origin = o
            if !inv.isEmpty { invite = inv }
            error = nil
        } catch {
            self.error = "Could not reach \(Pairing.originString(o)): \(error.localizedDescription)"
        }
    }

    private func pair(passkey: Bool) async {
        guard let o = origin else { return }
        busy = true
        defer { busy = false }
        do {
            let shared = info?.shared == true
            let name = device.trimmingCharacters(in: .whitespaces)
            let code = invite.trimmingCharacters(in: .whitespaces)
            var token: String
            var session = false
            if passkey {
                token = try await app.passkeys.register(origin: o, invite: code, device: name)
            } else {
                (token, session) = try await Pairing.pair(o, invite: shared ? code : "", device: name, code: self.code.trimmingCharacters(in: .whitespaces))
            }
            self.code = ""
            invite = ""
            try app.paired(Host(id: Pairing.originString(o), name: shared ? name : "", session: session), token: token)
            cancel?()
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func signIn() async {
        guard let o = origin else { return }
        busy = true
        defer { busy = false }
        do {
            let name = device.trimmingCharacters(in: .whitespaces)
            let token = try await app.passkeys.signIn(origin: o, device: name)
            try app.paired(Host(id: Pairing.originString(o), name: name, session: false), token: token)
            cancel?()
        } catch {
            self.error = error.localizedDescription
        }
    }
}
