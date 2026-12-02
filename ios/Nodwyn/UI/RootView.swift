import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        if let conn = app.conn, let desk = app.desk {
            Shell(conn: conn, desk: desk)
                .id(conn.host.id)
        } else {
            PairView()
        }
    }
}

// Shell is the console's frame on a phone: the top bar with the menu, the
// logo and how many things need you, the line saying which nodwyn this is,
// and the drawer with the task list.
struct Shell: View {
    @Environment(AppModel.self) private var app
    let conn: Connection
    let desk: Desk
    @State private var folds = Folds()

    var body: some View {
        @Bindable var app = app
        ZStack(alignment: .leading) {
            VStack(spacing: 0) {
            topBar
            NavigationStack(path: $app.route) {
                HomeView(desk: desk)
                    .navigationDestination(for: AppModel.Route.self) { route in
                        switch route {
                        case .task(let id): TaskView(desk: desk, id: id).id(id)
                        case .workflows: WorkflowsView(desk: desk)
                        case .search: SearchView(desk: desk)
                        case .settings: SettingsView(desk: desk)
                        case .hosts: HostsView()
                        }
                    }
            }
            }
            if app.drawer {
                Color.black.opacity(0.35).ignoresSafeArea().onTapGesture { withAnimation(.easeOut(duration: 0.2)) { app.drawer = false } }
                    .transition(.opacity)
                SidebarView(desk: desk)
                    .frame(maxWidth: 330)
                    .transition(.move(edge: .leading))
            }
        }
        .environment(folds)
        .background(Ink.bg.ignoresSafeArea())
    }

    private var topBar: some View {
        VStack(spacing: 0) {
            HStack {
                Button { withAnimation(.easeOut(duration: 0.2)) { app.drawer.toggle() } } label: {
                    Image(systemName: "line.3.horizontal").font(.system(size: 20, weight: .medium)).foregroundStyle(Ink.ink2).frame(width: 44, height: 44)
                }
                .accessibilityLabel("Tasks")
                Spacer()
                Button { app.home() } label: { Logo() }.buttonStyle(.plain)
                Spacer()
                needsYou.frame(minWidth: 44, alignment: .trailing)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 4)
            connectionLine
            Rectangle().fill(Ink.line).frame(height: 1)
        }
        .background(Ink.bg)
    }

    @ViewBuilder
    private var needsYou: some View {
        let n = desk.needsYou
        if n > 0 {
            Button {
                let waiting = desk.waiting
                if n == 1, waiting.count == 1 { app.open(.task(waiting[0].session.id)) } else { app.home() }
            } label: {
                Text("\(n) need\(n == 1 ? "s" : "") you").font(Face.sans(15, .semibold)).foregroundStyle(Ink.warnInk)
                    .padding(.horizontal, 14).padding(.vertical, 8)
                    .background(Ink.warnChip, in: Capsule())
            }
            .buttonStyle(.plain)
        }
    }

    @ViewBuilder
    private var connectionLine: some View {
        let (text, warn): (String, Bool) = {
            switch conn.state {
            case .live: return ("Connected to \(conn.who)", false)
            case .connecting, .idle: return ("Connecting to \(conn.host.label)…", false)
            case .down(let why):
                let when = conn.retryAt.map { " Trying again \($0.formatted(.relative(presentation: .numeric)))." } ?? ""
                // The system's words end in a full stop of their own.
                let said = why.hasSuffix(".") ? String(why.dropLast()) : why
                return ("Not connected to \(conn.host.label)\(said.isEmpty ? "" : ": \(said)").\(when)", true)
            case .unpaired(let why): return (why, true)
            }
        }()
        HStack(spacing: 8) {
            Text(text).font(Face.sans(14)).foregroundStyle(warn ? Ink.warnInk : Ink.ink2).lineLimit(2)
            Spacer(minLength: 0)
            if case .down = conn.state { Button("Retry") { conn.connect() }.font(Face.sans(14, .semibold)) }
            if case .unpaired = conn.state { Button("Pair again") { app.open(.hosts) }.font(Face.sans(14, .semibold)) }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(warn ? Ink.warnBg : Ink.sidebar)
    }
}
