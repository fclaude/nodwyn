import Network
import XCTest
@testable import Nodwyn

// What a task's page says after a message was sent. A turn runs while the
// call that began it is still being answered, and a short one is over before
// that: the end the page was told of is the last word.
@MainActor
final class SendTests: XCTestCase {
    func testATurnThatEndsBeforeItsSendIsAnsweredLeavesTheTaskIdle() async throws {
        try await sendsAndComesToRest(unattended: false)
    }

    func testARunThatEndsWhileTheListIsReadLeavesTheTaskIdle() async throws {
        try await sendsAndComesToRest(unattended: true)
    }

    private func sendsAndComesToRest(unattended: Bool) async throws {
        let idle: JSON = ["State": "idle", "Detail": ""]
        XCTAssertEqual(try Fixtures.schema().problems(idle, against: "payload.status"), [])
        let turn: [JSON] = [
            event("user.msg", 1, ["text": "Look for anything else"]),
            event("status", 0, idle),
        ]
        var asked: [String] = []
        let bridge = try await Bridge { method, reply in
            asked.append(method)
            switch method {
            case "hello": return [reply(["methods": ["session.list", "session.subscribe", "session.send", "session.run"]])]
            case "session.list": return [reply([["id": "t1", "title": "A task", "repo": "/work", "open": true, "busy": false]])]
            case "session.subscribe": return [reply(["page": ["events": [], "more": false, "through": 0], "pending": [], "busy": false])]
            // A turn's events may come on either side of the answer.
            case "session.send": return turn + [reply([:])]
            case "session.run": return [reply([:])] + turn
            default: return [reply([:])]
            }
        }
        defer { bridge.stop() }
        let conn = Connection(host: Host(id: "http://127.0.0.1:\(bridge.port)", name: "phone", session: false), token: "none")
        defer { conn.close() }
        conn.connect()
        try await until("the app connects") { conn.live }
        let model = TaskModel(id: "t1", desk: Desk(conn: conn))
        model.start()
        defer { model.stop() }
        try await until("the task is read") { !model.loading && model.open }
        XCTAssertFalse(model.busy)

        let sent = await model.send("Look for anything else", unattended: unattended)
        XCTAssert(sent, model.notice ?? "the message did not go")
        XCTAssert(asked.contains(unattended ? "session.run" : "session.send"))
        try await until("the page says the turn is over") { !model.busy }
    }

    private func event(_ kind: String, _ seq: Int, _ payload: JSON) -> JSON {
        ["jsonrpc": "2.0", "method": "session.event", "params": ["id": "t1", "seq": .number(Double(seq)), "kind": .string(kind), "payload": payload]]
    }

    private func until(_ what: String, _ holds: () -> Bool) async throws {
        for _ in 0..<500 {
            if holds() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTFail("it never came to this: \(what)")
        throw CancellationError()
    }
}

// Bridge is a console's socket on this machine that answers each request
// with the frames a test gives, in their order.
@MainActor
private final class Bridge {
    typealias Reply = (JSON) -> JSON
    private let listener: NWListener
    private let answer: (String, Reply) -> [JSON]
    private var sockets: [NWConnection] = []
    var port: UInt16 { listener.port?.rawValue ?? 0 }

    init(_ answer: @escaping (String, Reply) -> [JSON]) async throws {
        self.answer = answer
        let socket = NWProtocolWebSocket.Options()
        socket.setClientRequestHandler(.main) { _, _ in
            NWProtocolWebSocket.Response(status: .accept, subprotocol: "nodwyn")
        }
        let parameters = NWParameters.tcp
        parameters.requiredInterfaceType = .loopback
        parameters.defaultProtocolStack.applicationProtocols.insert(socket, at: 0)
        listener = try NWListener(using: parameters)
        listener.newConnectionHandler = { [weak self] connection in
            MainActor.assumeIsolated {
                self?.sockets.append(connection)
                connection.start(queue: .main)
                self?.receive(connection)
            }
        }
        listener.start(queue: .main)
        for _ in 0..<500 where port == 0 { try await Task.sleep(for: .milliseconds(10)) }
        guard port != 0 else { throw CancellationError() }
    }

    func stop() {
        for s in sockets { s.cancel() }
        listener.cancel()
    }

    private func receive(_ connection: NWConnection) {
        connection.receiveMessage { [weak self] data, _, _, error in
            MainActor.assumeIsolated {
                guard let self, error == nil, let data, let request = JSON.parse(data) else { return }
                for frame in self.answer(request["method"].str, { ["jsonrpc": "2.0", "id": request["id"], "result": $0] }) {
                    let text = NWConnection.ContentContext(identifier: "text", metadata: [NWProtocolWebSocket.Metadata(opcode: .text)])
                    connection.send(content: frame.data(), contentContext: text, completion: .idempotent)
                }
                self.receive(connection)
            }
        }
    }
}
