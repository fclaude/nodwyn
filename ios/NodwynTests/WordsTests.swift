import XCTest
@testable import Nodwyn

// The app says things in the console's words (Words.swift, after dom.js and
// transcript.js), and reads session.list's entries as desk.js does.
final class WordsTests: XCTestCase {
    func testCostsAndSizes() {
        XCTAssertEqual(usd(0, estimated: false), "$0.0000")
        XCTAssertEqual(usd(0.00005, estimated: false), "<$0.0001")
        XCTAssertEqual(usd(0.0123, estimated: true), "≈$0.012")
        XCTAssertEqual(usd(12.5, estimated: false), "$12.50")
        XCTAssertEqual(sizeOf(512), "512 B")
        XCTAssertEqual(sizeOf(1484524), "1.4 MB")
        XCTAssertEqual(spanWords(1500), "1.5 s")
        XCTAssertEqual(spanWords(125_000), "2 m 5 s")
    }

    func testDiffStatsCountLinesNotHeaders() {
        XCTAssertEqual(diffStats("--- a\n+++ b\n@@ -1 +1,2 @@\n-x\n+y\n+++z").plus, 2)
        XCTAssertEqual(diffStats("--- a\n+++ b\n@@ -1 +1,2 @@\n-x\n+y\n+++z").minus, 1)
    }

    func testAListAllowsOnlyAPlainCommandOrWrite() {
        XCTAssertTrue(plainConfirm(["kind": "prompt.confirm", "payload": ["Prompt": ["Prim": "shell-exec", "Security": false, "Egress": .null]]]))
        XCTAssertFalse(plainConfirm(["kind": "prompt.confirm", "payload": ["Prompt": ["Prim": "fs-edit", "Path": "Makefile", "Security": true]]]))
        XCTAssertFalse(plainConfirm(["kind": "prompt.confirm", "payload": ["Prompt": ["Prim": "http-post", "Security": false, "Egress": ["Host": "example.com"]]]]))
        XCTAssertFalse(plainConfirm(["kind": "prompt.checkpoint", "payload": ["Checkpoint": ["dimension": "cost"]]]))
    }

    func testAPlanReadsAsItsSteps() throws {
        let records = try Fixtures.log("plan-and-edit")
        let plan = try XCTUnwrap(records.first { $0["kind"] == "gate.plan" })["payload"]["plan"].str
        let steps = planSteps(plan)
        XCTAssertEqual(steps.count, 4)
        XCTAssertEqual(stepTitle(steps[0]), "Change: app.js sessionRow")
        XCTAssertEqual(planSteps("Just tidy up.\nThen stop."), ["Just tidy up. Then stop."])
    }

    func testCommandsAndCallsInALine() {
        XCTAssertEqual(commandLine(["cmd": "ls", "args": ["-la"]]), "ls -la")
        XCTAssertEqual(commandLine(.string(#"{"cmd":"go","args":["test","./..."]}"#)), "go test ./...")
        XCTAssertEqual(callSummary("index-search", ["query": "sessionRow", "scope": "repo"]), "“sessionRow” in the repository")
        XCTAssertEqual(exitStatus("exit 2: failed"), 2)
        XCTAssertNil(exitStatus("ok"))
        XCTAssertEqual(toolLabel("notes__search"), "notes/search")
        XCTAssertTrue(isMCP("notes__search"))
        XCTAssertFalse(isMCP("__x"))
    }

    func testASessionListEntry() {
        let entry: JSON = [
            "id": "20261220T055602Z-a34dc6e1", "repo": "/work/project/.nodwyn/worktrees/a34dc6e1", "title": "",
            "first_message": "Write   from\nthe phone", "archived": false, "changes": ["notes/phone.md"],
            "worktree": ["repository": "/work/project", "branch": "nodwyn/a34dc6e1"],
        ]
        let s = Session(id: entry["id"].str, raw: entry, open: true, busy: false, needsAnswer: false)
        XCTAssertEqual(s.title, "Write from the phone")
        // A task in a worktree of its own belongs to its repository's folder.
        XCTAssertEqual(s.project, "/work/project")
        XCTAssertEqual(s.branch, "nodwyn/a34dc6e1")
        XCTAssertEqual(s.changes, ["notes/phone.md"])
        let bare = Session(id: "x", raw: ["repo": "/work/receipts"], open: false, busy: false, needsAnswer: false)
        XCTAssertEqual(bare.title, "Untitled task")
        XCTAssertEqual(bare.project, "/work/receipts")
    }
}
