import XCTest
@testable import Nodwyn

// Transcript.swift is a port of transcript.js: these draw logs the daemon
// wrote, and live events in the contract's shapes, and check the turns,
// folds and words a person reads, which are the console's.
@MainActor
final class TranscriptTests: XCTestCase {
    private func drawn(_ events: [JSON]) -> Transcript {
        let t = Transcript()
        t.render(events)
        return t
    }

    func testAWorktreeTaskReadsAsTheConsoleShowsIt() throws {
        let t = drawn(try Fixtures.log("worktree-review-attach"))
        XCTAssertEqual(t.nodes.map(\.kind), [.agent, .user, .agent, .user, .agent, .user, .agent])
        XCTAssertFalse(t.empty)
        let lines = outline(t.nodes)
        // The worktree is said before the first message, behind Activity.
        XCTAssertEqual(lines[1], "  activity Activity | 1 note")
        XCTAssertEqual(lines[2], "    audit Working in a git worktree of its own, on nodwyn/a34dc6e1, from main at 1660602.")
        // A write folds into Edited, and the reply follows it.
        let first = t.nodes[2]
        XCTAssertEqual(first.children.first?.what, "Edited: 1 file")
        XCTAssertEqual(first.children.first?.children.first?.label, "Edited")
        XCTAssertEqual(first.children.first?.children.first?.children.first?.cls, "ok")
        XCTAssertEqual(first.children.last?.kind, .prose)
        XCTAssertEqual(first.children.last?.text, "Written.")
        // A review arrives as the person's message, as the daemon wrote it.
        XCTAssertTrue(t.nodes[3].text.hasPrefix("Code review of your changes in this worktree."))
        XCTAssertTrue(t.nodes[3].text.contains("1. (line 1) Say which phone"))
        // The file attached just before a message belongs to it.
        let you = t.nodes[5]
        XCTAssertEqual(you.text, "Here is a picture")
        XCTAssertEqual(you.children.map(\.label), ["photo-20261219-215733.jpg"])
        XCTAssertEqual(you.children.first?.what, "image · 1.4 MB")
        // Nothing kept the folder before a turn, so no message offers Undo.
        XCTAssertEqual(t.nodes.filter { $0.turn > 0 }.count, 0)
    }

    // A run works by itself for turns on end: the person reads what they
    // asked once, how it went on, who answered its questions and how it
    // ended, and none of what the harness tells the model about runs.
    func testAnUnattendedRunReadsAsOneRequest() {
        let t = drawn([
            event("session.resume", ["moved": true]),
            event("run.state", ["status": "running", "task": "Grow it", "unattended": true]),
            event("run.turn", ["number": 1]),
            event("user.msg", ["text": "Run task:\nGrow it\n\nThis is turn 1."]),
            event("tool.call", ["id": "a", "name": "shell-exec", "origin": "model", "args": ["cmd": "make"]]),
            event("guard.decision", ["prim": "shell-exec", "origin": "model", "decision": "confirm", "answer": "no", "actor": "unattended"]),
            event("tool.result", ["id": "a", "name": "shell-exec", "ok": false, "error": "denied", "ms": 1]),
            event("llm.resp", ["content": "Half of it."]),
            event("run.checkpoint", ["number": 1, "allowed": true, "actor": "unattended", "reason": "turn 1 changed the files"]),
            event("run.turn", ["number": 2]),
            event("user.msg", ["text": "Run task:\nGrow it\n\nThis is turn 2."]),
            event("llm.resp", ["content": "All of it.\nNODWYN_RUN_COMPLETE"]),
            event("run.state", ["status": "completed", "task": "Grow it", "unattended": true]),
            event("session.resume", ["moved": true]),
            event("user.msg", ["text": "Thanks"]),
        ])
        XCTAssertEqual(t.nodes.filter { $0.kind == .user }.map(\.text), ["Grow it", "Thanks"])
        let lines = outline(t.nodes).joined(separator: "\n")
        for words in ["Unattended run started: questions are answered no", "Went on by itself: turn 1 changed the files", "All of it.", "Unattended run finished: the model says the work is done"] {
            XCTAssertTrue(lines.contains(words), "“\(words)” is not in:\n\(lines)")
        }
        func results(_ nodes: [TNode]) -> String { nodes.map { $0.result + results($0.children) }.joined(separator: "\n") }
        XCTAssertTrue(results(t.nodes).contains("declined: nobody to ask"), results(t.nodes))
        for words in ["NODWYN_RUN_COMPLETE", "Run task:", "Resumed"] {
            XCTAssertFalse(lines.contains(words), "“\(words)” is in:\n\(lines)")
        }
    }

    // One that stopped says why once, whoever said it.
    func testARunThatStoppedSaysWhyOnce() {
        let stopped: JSON = ["status": "stopped", "reason": "turn 1 changed nothing", "unattended": true]
        let judged = drawn([event("run.checkpoint", ["number": 1, "allowed": false, "actor": "unattended", "reason": "turn 1 changed nothing"]), event("run.state", stopped)])
        XCTAssertEqual(outline(judged.nodes).filter { $0.contains("changed nothing") }.count, 1)
        let cut = drawn([event("run.state", stopped)])
        XCTAssertTrue(outline(cut.nodes).joined().contains("Unattended run stopped: turn 1 changed nothing"))
    }

    // The page lays out every entry it shows, so a long conversation opens on
    // its latest ones; what arrives later is added and nothing drops away.
    func testALongConversationOpensOnItsLatestEntries() {
        let t = drawn((1...50).map { (n: Int) in event("user.msg", ["text": .string("message \(n)")], seq: n) })
        t.publish()
        XCTAssertEqual(t.shown.count, 50)
        t.showLatest()
        XCTAssertEqual(t.shown.map(\.text), (21...50).map { "message \($0)" })
        t.draw(event("user.msg", ["text": "message 51"], seq: 51))
        t.publish()
        XCTAssertEqual(t.shown.map(\.text), (21...51).map { "message \($0)" })
        t.showEarlier()
        XCTAssertEqual(t.from, 0)
        XCTAssertEqual(t.shown.count, 51)
        // Read again with an earlier run ahead of it, it keeps what it drew
        // and adds a page.
        t.showLatest(keep: 5)
        XCTAssertEqual(t.shown.first?.text, "message 17")
        t.reset()
        XCTAssertEqual(t.from, 0)
    }

    func testAPlannedTaskFoldsItsLooksAndShowsTheCommandItWaitsOn() throws {
        let t = drawn(try Fixtures.log("plan-and-edit"))
        let lines = outline(t.nodes)
        XCTAssertEqual(t.nodes.map(\.kind), [.user, .agent])
        let agent = t.nodes[1]
        let folds = agent.children.filter { $0.kind == .activity }
        XCTAssertEqual(folds.count, 2)
        XCTAssertEqual(folds[0].what, "6 notes · Looked around: read 2 files · searched once · listed 1 folder")
        XCTAssertTrue(lines.contains("    audit Made a plan · 4 steps"), lines.joined(separator: "\n"))
        XCTAssertTrue(lines.contains("    audit Steps 1, 2 of 4 marked done"), lines.joined(separator: "\n"))
        // The log ends on a command waiting for its confirm.
        XCTAssertEqual(folds[1].what, "1 note · Edited: 1 file · Running a command · ls -la · running…")
        XCTAssertEqual(agent.children.filter { $0.kind == .prose }.count, 1)
    }

    func testATurnSnapshotOffersUndoOnTheMessageThatBeganIt() throws {
        let schema = try Fixtures.schema()
        let snapshot: JSON = ["turn": 3, "commit": "4f1c2a9e"]
        XCTAssertEqual(schema.problems(snapshot, against: "payload.turn.snapshot"), [])

        let t = Transcript()
        // One before any message has nothing to mark.
        t.draw(event("turn.snapshot", ["turn": 1, "commit": "0"], seq: 1))
        t.draw(event("user.msg", ["text": "Tidy the notes"], seq: 3))
        t.draw(event("turn.snapshot", snapshot, seq: 4))
        // A second record for the same message does not move its turn.
        t.draw(event("turn.snapshot", ["turn": 9, "commit": "1"], seq: 5))
        t.draw(event("llm.resp", ["content": "Tidied."], seq: 6))
        t.draw(event("turn.end", ["outcome": "completed"], seq: 7))
        t.draw(event("user.msg", ["text": "And the readme"], seq: 8))
        t.publish()
        let messages = t.nodes.filter { $0.kind == .user }
        XCTAssertEqual(messages.map(\.turn), [3, 0])
        t.draw(event("turn.snapshot", ["turn": 8, "commit": "2"], seq: 9))
        XCTAssertEqual(messages.map(\.turn), [3, 8])
    }

    func testTheWorkBoxsConnectionsAreSaidAsTheConsoleSaysThem() throws {
        let schema = try Fixtures.schema()
        let refused: JSON = ["method": "CONNECT", "host": "example.com", "port": 443, "allowed": false, "proxy": true, "reason": "not one of the project's hosts"]
        let reached: JSON = ["method": "CONNECT", "host": "proxy.golang.org", "port": 443, "allowed": true, "proxy": true, "reason": ""]
        let dropped: JSON = ["method": "", "host": "", "port": 0, "allowed": false, "proxy": true, "reason": "", "dropped": 12]
        for p in [refused, reached, dropped] { XCTAssertEqual(schema.problems(p, against: "payload.box.egress"), []) }

        let t = drawn([event("user.msg", ["text": "Fetch the modules"], seq: 1), event("box.egress", reached, seq: 2), event("box.egress", refused, seq: 3), event("box.egress", dropped, seq: 4)])
        let agent = try XCTUnwrap(t.nodes.last)
        // What reached a host is routine, behind Activity; a refusal is
        // news, in view.
        XCTAssertEqual(agent.children.first?.kind, .activity)
        XCTAssertEqual(agent.children.first?.children.first?.label, "The work box reached proxy.golang.org:443")
        let shown = agent.children.filter { $0.kind == .audit }
        XCTAssertEqual(shown.map(\.label), ["The work box was refused example.com:443", "The work box: 12 more connections were not recorded"])
        XCTAssertEqual(shown.map(\.cls), ["bad", "bad"])
        XCTAssertEqual(shown.first?.detail, "not one of the project's hosts")
    }

    func testAStreamedReplyGivesWayToTheRecordedOne() {
        let t = Transcript()
        t.draw(event("user.msg", ["text": "Say hello"], seq: 1))
        t.draw(event("stream.text", ["Text": "Hel"]))
        t.draw(event("stream.text", ["Text": "lo"]))
        t.publish()
        let streaming = t.nodes.last?.children.filter { $0.kind == .streaming } ?? []
        XCTAssertEqual(streaming.map(\.text), ["Hello"])
        t.draw(event("llm.resp", ["content": "Hello."], seq: 2))
        t.publish()
        let agent = t.nodes.last!
        XCTAssertEqual(agent.children.filter { $0.kind == .streaming }.count, 0)
        XCTAssertEqual(agent.children.filter { $0.kind == .prose }.map(\.text), ["Hello."])
    }

    func testResetEmptiesIt() throws {
        let t = drawn(try Fixtures.log("worktree-review-attach"))
        let before = t.version
        t.reset()
        XCTAssertTrue(t.nodes.isEmpty)
        XCTAssertTrue(t.empty)
        XCTAssertGreaterThan(t.version, before)
    }
}
