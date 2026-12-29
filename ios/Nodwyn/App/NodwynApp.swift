import SwiftUI

@main
struct NodwynApp: App {
    @State private var app = AppModel()
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(app)
                .tint(Ink.accent)
                .onChange(of: phase) { _, now in
                    // A phone that slept or changed network gives back its
                    // socket: coming to the front connects again at once.
                    if now == .active { app.conn?.wake() }
                }
        }
    }
}

// AppModel holds the paired hosts and the one the app shows, its connection
// and its desk. Choosing another host closes the old connection; nothing of
// one host's is shown under another's name.
@MainActor
@Observable
final class AppModel {
    let hosts = HostList()
    let passkeys = Passkeys()
    private(set) var conn: Connection?
    private(set) var desk: Desk?
    var route: [Route] = []
    var drawer = false
    @ObservationIgnored private var listener: UUID?
    @ObservationIgnored private var lastState: Connection.State = .idle

    enum Route: Hashable {
        case task(String)
        case schedules
        case search
        case settings
        case hosts
    }

    init() {
        if let host = hosts.current { connect(host) }
    }

    func connect(_ host: Host) {
        conn?.close()
        guard let token = hosts.token(host) else {
            conn = nil
            desk = nil
            return
        }
        hosts.choose(host)
        let c = Connection(host: host, token: token)
        // A setup change held back for a touch asks for the passkey here,
        // as the console's dialog does.
        if host.secure && !host.session {
            c.confirmTouch = { [passkeys] in try await passkeys.touch(origin: host.origin, token: token) }
        }
        let d = Desk(conn: c)
        conn = c
        desk = d
        route = []
        // Another host's connection was live: this one starts its desk
        // when it is.
        lastState = .idle
        watch(c, d)
        c.connect()
    }

    // watch starts the desk each time the connection goes live: after a
    // reconnect the list, the questions and the watch feed are read again.
    private func watch(_ c: Connection, _ d: Desk) {
        withObservationTracking {
            _ = c.state
        } onChange: { [weak self] in
            Task { @MainActor in
                guard let self, self.conn === c else { return }
                if c.state == .live, self.lastState != .live { await d.start() }
                self.lastState = c.state
                self.watch(c, d)
            }
        }
    }

    func paired(_ host: Host, token: String) throws {
        try hosts.add(host, token: token)
        connect(host)
    }

    func forget(_ host: Host) {
        // Reconnect only when forgetting the current host left no connection.
        // A live connection to another host must not be torn down, whether or
        // not that other host was the current one.
        let wasCurrent = hosts.current?.id == host.id
        if conn?.host.id == host.id {
            conn?.close()
            conn = nil
            desk = nil
        }
        hosts.forget(host)
        if wasCurrent, conn == nil, let next = hosts.current { connect(next) }
    }

    func open(_ route: Route) {
        drawer = false
        if case .task = route, case .task = self.route.last { self.route.removeLast() }
        self.route.append(route)
    }

    func home() {
        drawer = false
        route = []
    }
}
