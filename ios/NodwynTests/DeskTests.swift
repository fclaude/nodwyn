import XCTest
@testable import Nodwyn

// Home's task classifications are the console's desk.js predicates, not a
// second interpretation in the view.
final class DeskTests: XCTestCase {
    func testEveryHomeClassificationMatchesTheConsole() {
        for open in [false, true] {
            for needsAnswer in [false, true] {
                for busy in [false, true] {
                    for running in [false, true] {
                        for archived in [false, true] {
                            let run: JSON = running ? ["status": "running"] : .null
                            let session = Session(id: "s", raw: ["archived": .bool(archived), "run": run], open: open, busy: busy, needsAnswer: needsAnswer)
                            let caseName = "open \(open), needsAnswer \(needsAnswer), busy \(busy), running \(running), archived \(archived)"
                            XCTAssertEqual(session.needsYou, open && needsAnswer, caseName)
                            XCTAssertEqual(session.running, open && !needsAnswer && (busy || running), caseName)
                            XCTAssertEqual(session.recent, !archived && !(open && (needsAnswer || busy || running)), caseName)
                        }
                    }
                }
            }
        }
    }

    func testWaitingTasksUseTheFlagBeforeAttentionArrives() {
        let waiting = Session(id: "waiting", raw: [:], open: true, busy: false, needsAnswer: true)
        let running = Session(id: "running", raw: [:], open: true, busy: true, needsAnswer: false)
        let withoutEvents = waitingTasks([waiting, running], pending: [:])
        XCTAssertEqual(withoutEvents.count, 1)
        XCTAssertEqual(withoutEvents[0].session.id, "waiting")
        XCTAssertNil(withoutEvents[0].event)
        let fallback = PromptSummary(withoutEvents[0].event)
        XCTAssertEqual(fallback.kind, "Approval")
        XCTAssertEqual(fallback.tool, "")
        XCTAssertEqual(fallback.title, "Waiting for your answer")

        let events: [JSON] = [
            ["kind": "prompt.confirm", "payload": ["ID": "p1"]],
            ["kind": "prompt.choice", "payload": ["ID": "p2"]],
        ]
        let withEvents = waitingTasks([waiting], pending: ["waiting": events])
        XCTAssertEqual(withEvents.count, 1, "home.js shows one card per task, not one per event")
        XCTAssertEqual(withEvents[0].event?["payload"]["ID"].str, "p1")
    }

    func testRecentlyFinishedKeepsTheConsoleFiveTaskLimit() {
        let sessions = (0..<7).map { Session(id: "s\($0)", raw: [:], open: false, busy: false, needsAnswer: false) }
        XCTAssertEqual(recentTasks(sessions).map(\.id), ["s0", "s1", "s2", "s3", "s4"])
    }
}
