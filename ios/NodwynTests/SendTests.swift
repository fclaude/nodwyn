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

    func testACancelledStreamFlushDoesNotPublishItsSuccessor() async throws {
        let (bridge, conn, model) = try await loadedModel()
        defer { bridge.stop() }
        defer { conn.close() }
        defer { model.stop() }

        model.frame("session.event", rpcEvent("stream.text", 0, ["Text": "A"])["params"])
        // The status flushes A and cancels its sleeping task. B is assigned
        // before that cancelled task gets another turn on the main actor.
        model.frame("session.event", rpcEvent("status", 0, ["State": "busy"])["params"])
        let published = model.transcript.version
        model.frame("session.event", rpcEvent("stream.text", 0, ["Text": "B"])["params"])
        for _ in 0..<5 { await Task.yield() }
        model.frame("session.event", rpcEvent("stream.text", 0, ["Text": "C"])["params"])
        try await until("the coalesced fragments") { self.transcriptText(model).contains("BC") }
        XCTAssertEqual(model.transcript.version - published, 1, "the cancelled flush published its successor early")
    }

    func testAStreamFlushesAfterStopAndStart() async throws {
        let (bridge, conn, model) = try await loadedModel()
        defer { bridge.stop() }
        defer { conn.close() }
        defer { model.stop() }

        model.frame("session.event", rpcEvent("stream.text", 0, ["Text": "before"])["params"])
        model.stop()
        let version = model.transcript.version
        // Neither the cancelled task nor an orphaned one may publish the
        // fragment while the page is stopped; the debounce is 80 ms.
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(model.transcript.version, version, "the cancelled flush published after stop()")
        model.start()
        try await until("the task is read again") {
            model.transcript.version > version && !model.loading && model.open
        }
        model.frame("session.event", rpcEvent("stream.text", 0, ["Text": "after"])["params"])
        try await until("the fragment after the restart") { self.transcriptText(model).contains("after") }
    }

    private func loadedModel() async throws -> (Bridge, Connection, TaskModel) {
        let bridge = try await Bridge { method, reply in
            switch method {
            case "hello": return [reply(["methods": ["session.list", "session.subscribe", "session.unsubscribe"]])]
            case "session.list": return [reply([["id": "t1", "title": "A task", "repo": "/work", "open": true, "busy": false]])]
            case "session.subscribe": return [reply(["page": ["events": [], "more": false, "through": 0], "pending": [], "busy": false])]
            default: return [reply([:])]
            }
        }
        let conn = Connection(host: Host(id: "http://127.0.0.1:\(bridge.port)", name: "phone", session: false), token: "none")
        let model = TaskModel(id: "t1", desk: Desk(conn: conn))
        do {
            conn.connect()
            try await until("the app connects") { conn.live }
            model.start()
            try await until("the task is read") { !model.loading && model.open }
            return (bridge, conn, model)
        } catch {
            model.stop()
            conn.close()
            bridge.stop()
            throw error
        }
    }

    private func transcriptText(_ model: TaskModel) -> String {
        outline(model.transcript.shown).joined(separator: "\n")
    }

    private func sendsAndComesToRest(unattended: Bool) async throws {
        let idle: JSON = ["State": "idle", "Detail": ""]
        XCTAssertEqual(try Fixtures.schema().problems(idle, against: "payload.status"), [])
        let turn: [JSON] = [
            rpcEvent("user.msg", 1, ["text": "Look for anything else"]),
            rpcEvent("status", 0, idle),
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

    private func rpcEvent(_ kind: String, _ seq: Int, _ payload: JSON) -> JSON {
        ["jsonrpc": "2.0", "method": "session.event", "params": ["id": "t1", "seq": .number(Double(seq)), "kind": .string(kind), "payload": payload]]
    }

}
