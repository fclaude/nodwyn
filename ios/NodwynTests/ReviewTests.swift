import XCTest
@testable import Nodwyn

// A review names lines of the file as it is now (protocol.md,
// worktree.review), read from worktree.diff's unified diff as the console's
// parseDiff reads it, and is sent in the contract's shape.
final class ReviewTests: XCTestCase {
    // The demo's "Hold" task writes lines that begin with ++ and --, which
    // after the hunk header are an added line, not a file header.
    let diff = """
    --- a/notes/held.md
    +++ b/notes/held.md
    @@ -1,3 +1,4 @@ heading
     Hold it
    -old line
    +++count;
    +-- note
     tail
    \\ No newline at end of file
    """

    func testRowsNameTheLineOfTheFileAsItIsNow() {
        let rows = DiffRow.parse(diff)
        XCTAssertEqual(rows.map(\.kind), ["hunk", "ctx", "del", "add", "add", "ctx"])
        XCTAssertEqual(rows.map(\.text), ["heading", "Hold it", "old line", "++count;", "-- note", "tail"])
        // A removed line has no line now; context and added lines do. The
        // number shown for a removed line is the old file's, as the
        // console's preview shows it.
        XCTAssertEqual(rows.map(\.line), [nil, 1, nil, 2, 3, 4])
        XCTAssertEqual(rows.map(\.n), ["", "1", "2", "2", "3", "4"])
    }

    func testANoteNamesNoLine() {
        let rows = DiffRow.parse("(binary file)")
        XCTAssertEqual(rows, [DiffRow(kind: "note", n: "", sign: "", text: "(binary file)", line: nil)])
        XCTAssertEqual(DiffRow.parse("@@ -0,0 +1 @@\n+only").map(\.line), [nil, 1])
    }

    func testCommentsAreKeptByFileAndLine() {
        var review = Review()
        review.add(path: "notes/held.md", line: 2, text: "  Say why  \n")
        review.add(path: "notes/held.md", line: nil, text: "The whole file wants a heading")
        review.add(path: "app.js", line: 7, text: "   ") // says nothing
        review.add(path: "", line: 1, text: "no file")
        XCTAssertEqual(review.comments, [
            .init(path: "notes/held.md", line: 2, text: "Say why"),
            .init(path: "notes/held.md", line: nil, text: "The whole file wants a heading"),
        ])
        XCTAssertEqual(review.lines(in: "notes/held.md"), [2])
        XCTAssertEqual(review.lines(in: "app.js"), [])
        review.note = "Thanks"
        review.clear()
        XCTAssertTrue(review.isEmpty)
        XCTAssertEqual(review.note, "")
    }

    func testTheRequestKeepsToTheContract() throws {
        let schema = try Fixtures.schema()
        var review = Review()
        review.add(path: "notes/held.md", line: 2, text: "Say why")
        review.add(path: "notes/held.md", line: nil, text: "Add a heading")
        review.note = "  Looks close  "
        let params = review.params(id: "20261220T055602Z-a34dc6e1")
        let frame: JSON = ["jsonrpc": "2.0", "id": 4, "method": "worktree.review", "params": params]
        XCTAssertEqual(schema.problems(frame, against: "request.worktree.review"), [])
        // A whole-file comment has no line, and no comment carries the
        // line's text, which would reach the model as the person's words.
        XCTAssertEqual(params["comments"][0], ["path": "notes/held.md", "line": 2, "text": "Say why"])
        XCTAssertEqual(params["comments"][1], ["path": "notes/held.md", "text": "Add a heading"])
        XCTAssertEqual(params["note"], "Looks close")
        // A blank note is left out.
        review.note = " "
        XCTAssertTrue(review.params(id: "x")["note"].isNull)
    }

    func testTheCheckCatchesARequestOutsideTheContract() throws {
        // The schema check itself: a field the daemon does not take, and a
        // line that is not a whole number, are both reported.
        let schema = try Fixtures.schema()
        let frame: JSON = ["jsonrpc": "2.0", "id": 4, "method": "worktree.review", "params": ["id": "x", "comments": [["path": "a", "text": "b", "line": 1.5]], "quote": "file content"]]
        let problems = schema.problems(frame, against: "request.worktree.review")
        XCTAssertEqual(problems.count, 2, problems.joined(separator: "\n"))
    }
}
