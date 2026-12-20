import Foundation

// Connection is the app's socket to a console's bridge, as connection.js is
// the page's: it matches replies to requests and hands notifications to
// listeners. A dropped connection fails every outstanding request, which is
// never sent again, and is made again by itself after a wait that doubles
// from a second up to thirty (browser.md, "The conversation"). The bridge
// relays to the daemon one request at a time, as it does for the page.
@MainActor
@Observable
final class Connection {
    enum State: Equatable { case idle, connecting, live, down(String), unpaired(String) }

    let host: Host
    private let token: String
    private(set) var state: State = .idle
    private(set) var hello: JSON = .null
    private(set) var methods: Set<String> = []
    private(set) var retryAt: Date?

    // The bridge's refusal of a setup request from the person's device
    // before a touch of its passkey (server.go, errTouch). The app has no
    // passkey of its own yet (ADR 64), so it says so instead of asking.
    static let touchCode = -32030

    @ObservationIgnored private var task: URLSessionWebSocketTask?
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var nextID = 0
    @ObservationIgnored private var waiting: [Int: CheckedContinuation<JSON, Error>] = [:]
    @ObservationIgnored private var retries = 0
    @ObservationIgnored private var retryTask: Task<Void, Never>?
    @ObservationIgnored private var listeners: [UUID: (String, JSON) -> Void] = [:]
    @ObservationIgnored private var closed = false
    @ObservationIgnored private let delegate = SocketDelegate()
    @ObservationIgnored private lazy var urlSession = URLSession(configuration: .default, delegate: delegate, delegateQueue: .main)

    init(host: Host, token: String) {
        self.host = host
        self.token = token
        delegate.onClose = { [weak self] task, code, reason in
            MainActor.assumeIsolated { self?.closedBy(task, code: code, reason: reason) }
        }
    }

    var live: Bool { state == .live }
    func has(_ method: String) -> Bool { methods.contains(method) }

    // who is the account and host the daemon runs as, as the console's
    // header says it: "Connected to fc@host".
    var who: String {
        let account = hello["account"].str, name = hello["host"].str
        if name.isEmpty { return host.label }
        return account.isEmpty ? name : "\(account)@\(name)"
    }

    @discardableResult
    func onEvent(_ fn: @escaping (String, JSON) -> Void) -> UUID {
        let id = UUID()
        listeners[id] = fn
        return id
    }

    func removeListener(_ id: UUID) { listeners[id] = nil }

    func connect() {
        guard !closed else { return }
        retryTask?.cancel()
        retryAt = nil
        if let old = task {
            task = nil
            old.cancel(with: .goingAway, reason: nil)
        }
        fail("Reconnecting; no operation was retried.")
        state = .connecting
        generation += 1
        let gen = generation
        var components = URLComponents(url: host.origin, resolvingAgainstBaseURL: false)!
        components.scheme = host.secure ? "wss" : "ws"
        components.path = "/socket"
        var request = URLRequest(url: components.url!)
        request.timeoutInterval = 15
        Pairing.sign(&request, host: host, token: token)
        // The bridge chooses the console's subprotocol; this computer's
        // session rides beside it, since it is how a page sends it.
        request.setValue(host.session ? "nodwyn, nodwyn.session.\(token)" : "nodwyn", forHTTPHeaderField: "Sec-WebSocket-Protocol")
        let socket = urlSession.webSocketTask(with: request)
        socket.maximumMessageSize = 8 << 20
        task = socket
        socket.resume()
        receive(socket, gen: gen)
        Task {
            do {
                let hello = try await call("hello", ["protocol": 1])
                guard gen == generation else { return }
                self.hello = hello
                methods = Set(hello["methods"].array.compactMap(\.string))
                retries = 0
                state = .live
            } catch {
                guard gen == generation else { return }
                await lost(socket, opened: false, reason: error.localizedDescription)
            }
        }
    }

    // close ends the connection for good: the person left this host.
    func close() {
        closed = true
        retryTask?.cancel()
        task?.cancel(with: .goingAway, reason: nil)
        task = nil
        fail("Disconnected.")
        state = .idle
    }

    // wake is told that the app came back to the foreground: a wait to
    // reconnect ends at once, and a connection that looks live is asked to
    // answer, since after a sleep a socket can look open with nobody at the
    // other end.
    func wake() {
        switch state {
        case .down, .idle: connect()
        case .live:
            guard waiting.isEmpty else { return }
            let gen = generation
            Task {
                do { _ = try await call("hello", ["protocol": 1], timeout: 10) } catch {
                    if gen == generation, (error as? CallError)?.timedOut == true { connect() }
                }
            }
        default: break
        }
    }

    struct CallError: LocalizedError {
        var message: String
        var code: Int = 0
        var timedOut = false
        var errorDescription: String? { message }
    }

    // confirmTouch asks the person for a touch of their passkey, for a setup
    // request the bridge held back (touchCode), and says whether the touch
    // made this device the person's, which needs a new connection.
    @ObservationIgnored var confirmTouch: (() async throws -> Bool)?

    // call sends a request and returns its result. A setup request the bridge
    // held back for a touch of the passkey is sent again once the person gave
    // it, since it never reached the daemon (connection.js, afterTouch).
    func call(_ method: String, _ params: JSON = [:], timeout: TimeInterval = 35) async throws -> JSON {
        do {
            return try await send(method, params, timeout: timeout)
        } catch let error as CallError where error.code == Self.touchCode {
            guard let confirmTouch else {
                throw CallError(message: "This change needs your passkey: sign this device in with it in Settings › This device, or make the change in the console.", code: error.code)
            }
            if try await confirmTouch() {
                connect()
                throw CallError(message: "Confirmed. This device can now change nodwyn's setup: do it again.")
            }
            return try await send(method, params, timeout: timeout)
        }
    }

    private func send(_ method: String, _ params: JSON, timeout: TimeInterval) async throws -> JSON {
        guard let socket = task, state == .live || method == "hello" else {
            throw CallError(message: "Disconnected. Reconnect to reload; nothing was retried.")
        }
        nextID += 1
        let id = nextID
        let frame: JSON = ["jsonrpc": "2.0", "id": .number(Double(id)), "method": .string(method), "params": params]
        let text = String(decoding: frame.data(), as: UTF8.self)
        let result: JSON = try await withCheckedThrowingContinuation { continuation in
            waiting[id] = continuation
            socket.send(.string(text)) { [weak self] error in
                guard let error else { return }
                Task { @MainActor in self?.settle(id, .failure(CallError(message: error.localizedDescription))) }
            }
            Task { @MainActor [weak self] in
                try? await Task.sleep(for: .seconds(timeout))
                self?.settle(id, .failure(CallError(message: "Request timed out. Nothing was retried.", timedOut: true)))
            }
        }
        if case .unpaired = state {} else if method != "hello" {
            for fn in resultListeners.values { fn(method) }
        }
        return result
    }

    // upload sends one file to a task over the bridge (POST /attach), with
    // this connection's sign-in, and returns the daemon's receipt. It is
    // never retried: a failure leaves the file chosen.
    func upload(_ file: Attachment, to session: String) async throws -> JSON {
        guard state == .live else { throw CallError(message: "Disconnected. Nothing was uploaded.") }
        let request = file.request(host: host, token: token, session: session)
        let (body, response) = try await Attachment.uploads.upload(for: request, from: file.data)
        return try Attachment.receipt(name: file.name, status: (response as? HTTPURLResponse)?.statusCode ?? 0, body: body)
    }

    @ObservationIgnored private var resultListeners: [UUID: (String) -> Void] = [:]
    @discardableResult
    func onResult(_ fn: @escaping (String) -> Void) -> UUID {
        let id = UUID()
        resultListeners[id] = fn
        return id
    }

    private func settle(_ id: Int, _ result: Result<JSON, Error>) {
        guard let continuation = waiting.removeValue(forKey: id) else { return }
        continuation.resume(with: result)
    }

    private func fail(_ message: String) {
        let all = waiting
        waiting.removeAll()
        for c in all.values { c.resume(throwing: CallError(message: message)) }
    }

    private func receive(_ socket: URLSessionWebSocketTask, gen: Int) {
        socket.receive { [weak self] result in
            Task { @MainActor in
                guard let self, gen == self.generation else { return }
                switch result {
                case .success(let message):
                    let data: Data
                    switch message {
                    case .string(let s): data = Data(s.utf8)
                    case .data(let d): data = d
                    @unknown default: data = Data()
                    }
                    if let frame = JSON.parse(data) { self.handle(frame) }
                    self.receive(socket, gen: gen)
                case .failure(let error):
                    await self.lost(socket, opened: self.state == .live, reason: error.localizedDescription)
                }
            }
        }
    }

    private func handle(_ frame: JSON) {
        let method = frame["method"].str
        if method.isEmpty, let id = frame["id"].int {
            let error = frame["error"]
            if !error.isNull {
                settle(id, .failure(CallError(message: error["message"].str, code: error["code"].int ?? 0)))
            } else {
                settle(id, .success(frame["result"]))
            }
            return
        }
        for fn in listeners.values { fn(method, frame["params"]) }
    }

    @ObservationIgnored private var closeCode: Int?
    @ObservationIgnored private var closeReason = ""

    private func closedBy(_ socket: URLSessionWebSocketTask, code: Int, reason: String) {
        guard socket === task else { return }
        closeCode = code
        closeReason = reason
    }

    // lost is told the socket is gone. The bridge says why when it closes
    // on purpose: this device was revoked (1008), or the daemon is not
    // running (1013). A socket refused before it opened says nothing, so
    // the console is asked whether it takes this sign-in.
    private func lost(_ socket: URLSessionWebSocketTask, opened: Bool, reason: String) async {
        guard socket === task else { return }
        task = nil
        let code = closeCode ?? socket.closeCode.rawValue
        let why = closeReason.isEmpty ? (socket.closeReason.map { String(decoding: $0, as: UTF8.self) } ?? "") : closeReason
        closeCode = nil
        closeReason = ""
        fail("Connection lost; no operation was retried.")
        if code == 1008 {
            retries = 0
            state = .unpaired(why.isEmpty ? "This device was revoked." : why)
            return
        }
        if code == 1013 {
            retry(why.isEmpty ? "nodwyn is not running on that computer." : why, least: 5)
            return
        }
        if !opened, await Pairing.paired(host, token: token) == false {
            guard task == nil else { return }
            retries = 0
            state = .unpaired("The console no longer takes this device's sign-in: pair it again.")
            return
        }
        if task == nil { retry(reason) }
    }

    private func retry(_ detail: String, least: Double = 0) {
        guard !closed else { return }
        let wait = max(least, min(30, pow(2, Double(retries))))
        retries += 1
        retryAt = Date().addingTimeInterval(wait)
        state = .down(detail)
        retryTask?.cancel()
        retryTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled else { return }
            self?.connect()
        }
    }
}

// SocketDelegate hears the close frame's code and reason, which a failed
// receive does not carry.
final class SocketDelegate: NSObject, URLSessionWebSocketDelegate, @unchecked Sendable {
    var onClose: ((URLSessionWebSocketTask, Int, String) -> Void)?

    func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask, didCloseWith closeCode: URLSessionWebSocketTask.CloseCode, reason: Data?) {
        onClose?(webSocketTask, closeCode.rawValue, reason.map { String(decoding: $0, as: UTF8.self) } ?? "")
    }
}
