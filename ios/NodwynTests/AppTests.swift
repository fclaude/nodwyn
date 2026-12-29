import XCTest
@testable import Nodwyn

@MainActor
final class AppTests: XCTestCase {
    func testForgetPreservesAnotherLiveHostAndReconnectsTheConnectedHost() async throws {
        let defaults = UserDefaults.standard
        let savedHosts = defaults.data(forKey: "nodwyn.hosts")
        let savedCurrent = defaults.string(forKey: "nodwyn.current")
        defaults.removeObject(forKey: "nodwyn.hosts")
        defaults.removeObject(forKey: "nodwyn.current")
        defer {
            if let savedHosts { defaults.set(savedHosts, forKey: "nodwyn.hosts") } else { defaults.removeObject(forKey: "nodwyn.hosts") }
            if let savedCurrent { defaults.set(savedCurrent, forKey: "nodwyn.current") } else { defaults.removeObject(forKey: "nodwyn.current") }
        }

        let bridgeA = try await Bridge { _, reply in [reply(["methods": []])] }
        defer { bridgeA.stop() }
        let bridgeB = try await Bridge { _, reply in [reply(["methods": []])] }
        defer { bridgeB.stop() }
        let a = Host(id: "http://127.0.0.1:\(bridgeA.port)", name: "a", session: false)
        let b = Host(id: "http://127.0.0.1:\(bridgeB.port)", name: "b", session: false)
        let oldA = Keychain.read(a.id), oldB = Keychain.read(b.id)
        defer {
            if let oldA { Keychain.save(oldA, for: a.id) } else { Keychain.remove(a.id) }
            if let oldB { Keychain.save(oldB, for: b.id) } else { Keychain.remove(b.id) }
        }

        let app = AppModel()
        defer { app.conn?.close() }
        try app.hosts.add(a, token: "token-a")
        try app.hosts.add(b, token: "token-b")
        app.connect(b)
        try await until("host B is live") { app.conn?.live == true }
        let liveB = try XCTUnwrap(app.conn)

        // The current host and the live connection can be changed independently
        // through HostList's public API. Forgetting the current A must not replace
        // B's healthy connection with a new one.
        app.hosts.choose(a)
        app.forget(a)
        XCTAssertTrue(app.conn === liveB, "forgetting current A replaced the live B connection")
        XCTAssertTrue(app.conn?.live == true, "forgetting current A closed the live B connection")
        XCTAssertEqual(app.hosts.current?.id, b.id)
        XCTAssertNil(app.hosts.token(a))
        XCTAssertNotNil(app.hosts.token(b))

        // The ordinary path still reconnects: forgetting the connected current
        // host leaves no connection, so the remaining host is opened.
        try app.hosts.add(a, token: "token-a-again")
        app.connect(a)
        try await until("host A is live") { app.conn?.host.id == a.id && app.conn?.live == true }
        let liveA = try XCTUnwrap(app.conn)
        app.forget(a)
        XCTAssertTrue(app.conn !== liveA, "forgetting the connected host kept its closed connection")
        XCTAssertEqual(app.conn?.host.id, b.id)
        try await until("host B is live again") { app.conn?.host.id == b.id && app.conn?.live == true }
    }
}
