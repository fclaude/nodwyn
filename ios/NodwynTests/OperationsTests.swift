import XCTest
@testable import Nodwyn

// An operation's policy.result can arrive before the call that started it
// returns (protocol.md, "Policy editing"); whichever comes second runs the
// handler, once.
final class OperationsTests: XCTestCase {
    func testAResultThatArrivesFirstWaitsForItsCall() throws {
        let result: JSON = ["ID": "op-1", "Name": "undo", "Content": "", "Revision": "", "Exists": false, "Saved": true, "Err": ""]
        XCTAssertEqual(try Fixtures.schema().problems(result, against: "payload.policy.result"), [])
        var ops = Operations()
        ops.result(result)
        var got: [JSON] = []
        ops.expect("op-1") { got.append($0) }
        XCTAssertEqual(got, [result])
        // It is not delivered twice.
        ops.expect("op-1") { got.append($0) }
        XCTAssertEqual(got.count, 1)
    }

    func testACallThatReturnsFirstWaitsForItsResult() {
        var ops = Operations()
        var got: [String] = []
        ops.expect("op-2") { got.append($0["Err"].str) }
        ops.result(["ID": "op-3", "Err": "another client's"])
        XCTAssertEqual(got, [])
        ops.result(["ID": "op-2", "Err": "refused during a turn"])
        XCTAssertEqual(got, ["refused during a turn"])
        ops.result(["ID": "op-2", "Err": "again"])
        XCTAssertEqual(got, ["refused during a turn"])
    }

    func testNoIDIsNoOperation() {
        var ops = Operations()
        var ran = false
        ops.expect("") { _ in ran = true }
        ops.result(["Err": ""])
        XCTAssertFalse(ran)
    }
}
