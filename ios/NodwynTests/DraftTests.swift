import XCTest
@testable import Nodwyn

// The one-shot run choice belongs to the message being sent, not to whatever
// is typed while that send is in flight.
@MainActor
final class DraftTests: XCTestCase {
    func testAnUnchangedSuccessfulSendClearsTextAndConsumesUnattended() async {
        let draft = Draft()
        draft.text = "Ship it"
        draft.unattended = true
        var offered = false

        let cleared = await draft.send("Ship it") {
            offered = draft.unattended
            return true
        }

        XCTAssertTrue(offered, "the choice was reset before the send read it")
        XCTAssertTrue(cleared, "Home did not get the focus reset for unchanged text")
        XCTAssertEqual(draft.text, "")
        XCTAssertFalse(draft.unattended)
    }

    func testAppendedTextSurvivesButUnattendedIsConsumed() async {
        let draft = Draft()
        draft.text = "Ship it"
        draft.unattended = true

        let cleared = await draft.send("Ship it") {
            await Task.yield()
            draft.text = "Ship it, then test"
            return true
        }

        XCTAssertFalse(cleared, "Home dropped focus despite the newer text")
        XCTAssertEqual(draft.text, "Ship it, then test")
        XCTAssertFalse(draft.unattended, "the next message inherited the sent message's run choice")
    }

    func testReplacedTextSurvivesButUnattendedIsConsumed() async {
        let draft = Draft()
        draft.text = "Ship it"
        draft.unattended = true

        let cleared = await draft.send("Ship it") {
            await Task.yield()
            draft.text = "Write the notes instead"
            return true
        }

        XCTAssertFalse(cleared, "Home dropped focus despite the replacement text")
        XCTAssertEqual(draft.text, "Write the notes instead")
        XCTAssertFalse(draft.unattended, "the replacement inherited the sent message's run choice")
    }

    func testARefusedSendKeepsTextAndUnattended() async {
        let draft = Draft()
        draft.text = "Ship it"
        draft.unattended = true

        let cleared = await draft.send("Ship it") {
            draft.text = "Ship it, then test"
            return false
        }

        XCTAssertFalse(cleared)
        XCTAssertEqual(draft.text, "Ship it, then test")
        XCTAssertTrue(draft.unattended, "a refused send consumed the choice meant for the retry")
    }

    func testAThrownSendKeepsTextAndUnattendedAndPropagates() async throws {
        let draft = Draft()
        draft.text = "Ship it"
        draft.unattended = true

        do {
            _ = try await draft.send("Ship it") {
                draft.text = "Write the notes instead"
                throw SendFailure.refused
            }
            XCTFail("the send error was swallowed")
        } catch {
            XCTAssertEqual(error as? SendFailure, .refused)
        }
        XCTAssertEqual(draft.text, "Write the notes instead")
        XCTAssertTrue(draft.unattended, "a thrown send consumed the choice meant for the retry")
    }

    private enum SendFailure: Error, Equatable {
        case refused
    }
}
