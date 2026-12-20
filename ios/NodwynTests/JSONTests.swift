import XCTest
@testable import Nodwyn

// The app reads the daemon's payloads by name (JSON.swift): these check the
// readings a screen relies on, on the shapes the daemon sends.
final class JSONTests: XCTestCase {
    func testReadsARecordAsTheDaemonWritesIt() throws {
        let records = try Fixtures.log("worktree-review-attach")
        let start = try XCTUnwrap(records.first)
        XCTAssertEqual(start["seq"].int, 1)
        XCTAssertEqual(start["kind"].str, "session.start")
        XCTAssertEqual(start["payload"]["context"]["high_water"].double, 61440)
        let worktree = records[1]["payload"]
        XCTAssertEqual(worktree["branch"].str, "nodwyn/a34dc6e1")
        XCTAssertEqual(worktree["base"].str, "main")
        // A missing field reads as empty, as the console's `p.x || ""`.
        XCTAssertTrue(worktree["nothing"]["deeper"].isNull)
        XCTAssertEqual(worktree["nothing"].str, "")
    }

    func testNumbersAndBooleansReadAsTheConsoleReadsThem() {
        let v: JSON = ["n": 3, "f": 1.5, "big": .number(2e15), "t": true, "zero": 0, "empty": "", "list": [], "s": "7"]
        XCTAssertEqual(v["n"].str, "3") // a whole number has no ".0"
        XCTAssertEqual(v["f"].str, "1.5")
        XCTAssertEqual(v["s"].int, 7)
        XCTAssertEqual(v["n"].int, 3)
        // Truthiness is JavaScript's, but for an empty array or object.
        XCTAssertTrue(v["t"].bool)
        XCTAssertFalse(v["zero"].bool)
        XCTAssertFalse(v["empty"].bool)
        XCTAssertFalse(v["missing"].bool)
        XCTAssertTrue(v["list"].bool)
    }

    func testFirstTakesTheNameAFieldHasNow() {
        // Go events carry Text where newer ones carry text.
        let old: JSON = ["Text": "a"], new: JSON = ["text": "b"], both: JSON = ["Text": "a", "text": "b"]
        XCTAssertEqual(old.first("Text", "text").str, "a")
        XCTAssertEqual(new.first("Text", "text").str, "b")
        XCTAssertEqual(both.first("text", "Text").str, "b")
    }

    func testBooleansSurviveARoundTrip() throws {
        // JSONSerialization hands booleans over as NSNumber; they must come
        // back as booleans, not as 1 and 0, or a parameter changes type.
        let sent: JSON = ["archived": true, "count": 1, "name": "x", "list": [false, .null]]
        let back = try XCTUnwrap(JSON.parse(sent.data()))
        XCTAssertEqual(back, sent)
        XCTAssertEqual(back["archived"], .bool(true))
        XCTAssertEqual(back["count"], .number(1))
    }

    func testIndexingOutOfRangeIsNull() {
        let a: JSON = [1, 2]
        XCTAssertEqual(a[1], 2)
        XCTAssertTrue(a[2].isNull)
        XCTAssertTrue(a[-1].isNull)
        XCTAssertTrue(JSON.string("x")[0].isNull)
    }
}
