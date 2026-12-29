import SwiftUI

// Draft holds what is typed into either ask box. Only the box and the send
// button read it, so a keystroke redraws them and not the page around them,
// whose task lists and conversation are costly to lay out.
@MainActor
@Observable
final class Draft {
    var text = ""
    var unattended = false // for the message being written, and never kept
    var empty: Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    // send settles the box after its operation. A successful send consumes
    // the one-shot unattended choice even when another word was typed while
    // it was in flight; only unchanged text is cleared. The result says
    // whether it was cleared, so Home drops focus only in that case. A false
    // result or a thrown error leaves both the newer text and the choice for
    // the next attempt.
    @discardableResult
    func send(_ sent: String, operation: @MainActor () async throws -> Bool) async rethrows -> Bool {
        let succeeded = try await operation()
        guard succeeded else { return false }
        let unchanged = text == sent
        if unchanged { text = "" }
        unattended = false
        return unchanged
    }
}
