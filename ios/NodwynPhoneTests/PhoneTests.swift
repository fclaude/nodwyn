import XCTest

// PhoneTests drives the built app as a person does, against a real daemon and
// a real console on this Mac with a scripted model (ios/scripts/phone.sh
// starts them, and says in the environment where they are). It is one test,
// since each part needs the state the part before it left: a phone that
// pairs, works, puts a task away, runs one by itself, loses the console, and is revoked.
//
// A simulator's programs see the Mac's own files, so the test reads the
// folder the task works in: that an answer did what the screen says is
// checked where it happens, and not by what the app then draws.
final class PhoneTests: XCTestCase {
    private let app = XCUIApplication()
    private let env = ProcessInfo.processInfo.environment
    private var shots = 0

    // wait is how long the test gives a screen to show what it must. It is
    // long for a machine busy with other work; a passing run never uses it.
    private let wait: TimeInterval = 30

    override func setUp() {
        continueAfterFailure = false
    }

    override func tearDown() {
        if let run = testRun, run.totalFailureCount > 0 { shoot("failed") }
    }

    func testAPhonePairsWorksReconnectsAndIsRevoked() throws {
        let folder = try value("PHONE_FOLDER")
        let makefile = "\(folder)/Makefile"
        let before = try read(makefile)

        app.launch()
        try pair(link: value("PHONE_INVITE"))
        addFolder(folder)
        try editAndReview(makefile, before: before)
        try answerFromHome(folder)
        try putAway(folder)
        search()
        try runUnattended(folder)
        try reconnect()
        try revoke()
    }

    // MARK: The parts

    private func pair(link: String) throws {
        app.textFields["Console address"].enter(link, wait)
        app.buttons["Continue"].press(wait)
        // The link carries the invitation: only the name is left to give.
        let name = app.textFields["Name this device"]
        XCTAssert(name.comes(wait), "the pairing page never came")
        name.clear()
        name.enter("phone", wait)
        shoot("pair")
        app.buttons["Pair"].press(wait)
        shows("What should we get done?")
        shows("Connected to")
        shoot("home")
    }

    // addFolder gives a folder no task has used by its path, the only way to
    // start on a computer where nothing has run yet.
    private func addFolder(_ path: String) {
        app.buttons["Add a folder"].press(wait)
        app.alerts.textFields.firstMatch.enter(path, wait)
        app.alerts.buttons["Add"].press(wait)
        XCTAssert(app.buttons["console"].comes(wait), "the folder typed is not offered")
    }

    // editAndReview has a task ask before it edits a file, answers from the
    // task, comments on a line of the change, and takes it back.
    private func editAndReview(_ makefile: String, before: String) throws {
        start("Quiet the build")
        shows("Needs your answer")
        shows("@go build ./...")
        shoot("edit-asked")
        XCTAssertEqual(try read(makefile), before, "the file changed before the answer")

        // A person leaves the task and comes back to it from Home.
        app.buttons["Home"].press(wait)
        shows("Needs you")
        shoot("home-waiting")
        app.buttons["Review"].press(wait)
        app.buttons["Allow once"].press(wait)
        shows("Quieted: make no longer echoes")
        shoot("edit-done")
        XCTAssert(try read(makefile).contains("\t@go build ./..."), "the allowed edit is not in the file")

        openMenu("Changes")
        app.staticTexts.saying("@go build ./...").press(wait)
        app.fields["Your comment"].enter("Say why it is quiet.", wait)
        app.buttons["Add"].press(wait)
        shoot("review")
        app.buttons["Send review"].press(wait)
        shows("Say why it is quiet.")
        shows("Glad that helps.")
        XCTAssert(app.staticTexts.saying("Glad that helps.").isHittable, "the page did not follow the reply")
        shoot("review-sent")

        let undo = app.buttons["Undo this turn"].firstMatch
        for _ in 0..<8 where !undo.isHittable { app.swipeDown() }
        undo.press(wait)
        app.buttons["Undo"].press(wait)
        eventually("the undone edit is still in the file") { try self.read(makefile) == before }
        shoot("undone")
        app.buttons["Home"].press(wait)
    }

    // answerFromHome allows a plain write from the list, after which the task
    // runs a command in its box without asking, and denies a write to git's
    // own folder, which is a security confirmation.
    private func answerFromHome(_ folder: String) throws {
        start("Hold the note")
        shows("Needs your answer")
        app.buttons["Home"].press(wait)
        app.buttons["Allow once"].press(wait)
        eventually("the allowed note was not written") { FileManager.default.fileExists(atPath: "\(folder)/notes/held.md") }
        app.staticTexts.saying("Hold the note").press(wait)
        shows("Held, then released.")
        shoot("allowed")
        app.buttons["Home"].press(wait)

        // The scripted model writes notes/<the last word>.md.
        start("Write a note to ../.git/boats")
        shows("Needs your answer")
        app.buttons["Home"].press(wait)
        // It is answered where its reasons and its diff are, never from the
        // list, which offers Review alone.
        XCTAssert(app.buttons["Review"].comes(wait), "the question is not on Home")
        XCTAssertFalse(app.buttons["Allow once"].exists, "Home allows a security confirmation unseen")
        shoot("security-waiting")
        app.buttons["Review"].press(wait)
        shows("Security confirmation")
        app.buttons["Deny"].press(wait)
        shows("Written.")
        shoot("denied")
        XCTAssertFalse(FileManager.default.fileExists(atPath: "\(folder)/.git/boats.md"), "the denied note was written")
        app.buttons["Home"].press(wait)
    }

    // putAway stops a task that waits, names it, closes it, archives it, and
    // brings it back from among the archived ones. What it asked to write is
    // never written. Deleting it is for a device signed in with a passkey.
    private func putAway(_ folder: String) throws {
        start("Write a note to kites")
        shows("Needs your answer")
        app.buttons["Stop"].press(wait)
        eventually("the task did not stop") { !self.app.buttons["Stop"].exists && !self.app.staticTexts.saying("Needs your answer").exists }
        shoot("stopped")

        openMenu("Rename…")
        let name = app.alerts.textFields.firstMatch
        XCTAssert(name.comes(wait), "there is nowhere to give the name")
        name.clear()
        name.enter("Kites on hold", wait)
        app.alerts.buttons["Save"].press(wait)
        shows("Kites on hold")
        openMenu("Close")
        openMenu("Archive")
        app.buttons["Home"].press(wait)

        app.buttons["Tasks"].press(wait)
        turnOn("Show archived")
        shoot("archived")
        app.staticTexts.saying("Kites on hold").press(wait)
        app.buttons["More"].press(wait)
        XCTAssert(app.buttons["Bring back"].comes(wait), "an archived task cannot be brought back")
        XCTAssertFalse(app.buttons["Delete…"].exists, "a phone that was only invited is offered to delete a task")
        app.buttons["Bring back"].press(wait)
        app.buttons["Home"].press(wait)
        app.buttons["Tasks"].press(wait)
        eventually("the task is still archived") { !self.app.switches.saying("Show archived").exists }
        shows("Kites on hold")
        app.buttons["Close"].press(wait)
        XCTAssertFalse(FileManager.default.fileExists(atPath: "\(folder)/notes/kites.md"), "a stopped task wrote its note")
    }

    // search finds an earlier task of the folder by a word it was given, and
    // opens it.
    private func search() {
        app.buttons["Tasks"].press(wait)
        app.buttons["Search"].press(wait)
        app.fields["Words to find"].enter("boats", wait)
        app.buttons["Search"].press(wait)
        shows("1 task ")
        shoot("search")
        app.buttons.saying("../.git/boats").press(wait)
        shows("Written.")
        app.buttons["Home"].press(wait)
    }

    // runUnattended has a phone whose person signed in with their passkey
    // start work nobody answers, which one that was only invited is not
    // offered: from a new task until it is done, and from a reply until a turn
    // changes nothing. Each time the task is a conversation again afterwards,
    // whose questions come to the phone.
    private func runUnattended(_ folder: String) throws {
        let readme = try read("\(folder)/README.md")
        XCTAssertFalse(app.switches.saying("Run unattended").exists, "a phone that only answers is offered an unattended run")
        try mac("vouch")
        turnOn("Run unattended")
        shoot("unattended-new")
        start("Grow the notes by two lines")
        shows("Unattended run finished: the model says the work is done")
        shoot("unattended-done")
        XCTAssertEqual(try read("\(folder)/notes/grown.md"), "Line 1.\nLine 2.\n", "the run's two turns did not both do their work")
        XCTAssertEqual(try read("\(folder)/README.md"), readme, "a write that asks went ahead with nobody to answer")
        XCTAssertFalse(app.staticTexts.saying("NODWYN_RUN_COMPLETE").exists, "the page shows the run's own marker")

        app.fields["Reply"].enter("Look for anything else", wait)
        turnOn("Run unattended")
        shoot("unattended-reply")
        app.buttons["Send"].press(wait)
        shows("Stopped by itself: turn 1 changed nothing")

        app.fields["Reply"].enter("Hold the note again", wait)
        app.buttons["Send"].press(wait)
        shows("Needs your answer")
        eventually("the keyboard stays over the question's buttons") { !self.app.keyboards.firstMatch.exists }
        shoot("asked-again")
        app.buttons["Allow once"].press(wait)
        shows("Held, then released.")
        app.buttons["Home"].press(wait)
        XCTAssertEqual(app.switches.saying("Run unattended").value as? String, "0", "the next task is unattended without being asked to be")
    }

    // reconnect puts the app away and brings it back, stops the console
    // under it, and starts the app again: it stays paired through each.
    private func reconnect() throws {
        XCUIDevice.shared.press(.home)
        app.activate()
        shows("Connected to")
        try mac("stop-console")
        shows("Not connected to")
        shoot("console-gone")
        try mac("start-console")
        shows("Connected to")
        app.terminate()
        app.launch()
        shows("What should we get done?")
        shows("Connected to")
        start("Is it still there?")
        shows("Glad that helps.")
        shoot("after-restart")
        app.buttons["Home"].press(wait)
    }

    // revoke has the Mac revoke this device: the app says so and offers to
    // pair again, and what it does next is refused.
    private func revoke() throws {
        try mac("revoke")
        XCTAssert(app.buttons["Pair again"].comes(wait), "a revoked phone does not say so")
        shoot("revoked")
    }

    // MARK: What a person does

    private func start(_ text: String) {
        app.buttons["console"].firstMatch.press(wait)
        app.textViews["Describe the task"].enter(text, wait)
        app.buttons["Start the task"].press(wait)
    }

    // turnOn taps a switch at its knob: a tap on its words does nothing.
    private func turnOn(_ label: String) {
        let row = app.switches.saying(label)
        XCTAssert(row.comes(wait), "there is no switch “\(label)”")
        row.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.5)).tap()
        eventually("“\(label)” did not turn on") { row.value as? String == "1" }
    }

    private func openMenu(_ item: String) {
        app.buttons["More"].press(wait)
        app.buttons[item].press(wait)
    }

    private func shows(_ text: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssert(app.staticTexts.saying(text).comes(wait), "the screen never says “\(text)”", file: file, line: line)
    }

    // MARK: The Mac

    // mac has ios/scripts/phone.sh do one of the few things it knows on the
    // computer nodwyn runs on, and waits until it is done.
    private func mac(_ what: String) throws {
        let dir = try value("PHONE_REQUESTS")
        try Data().write(to: URL(filePath: "\(dir)/\(what)"))
        eventually("the Mac never did \(what)") { FileManager.default.fileExists(atPath: "\(dir)/\(what).done") }
    }

    private func value(_ name: String) throws -> String {
        try XCTUnwrap(env[name], "\(name) is not set: run ios/scripts/phone.sh")
    }

    private func read(_ path: String) throws -> String {
        try String(contentsOfFile: path, encoding: .utf8)
    }

    private func eventually(_ why: String, _ holds: () throws -> Bool) {
        let end = Date().addingTimeInterval(wait)
        while Date() < end {
            if (try? holds()) == true { return }
            Thread.sleep(forTimeInterval: 0.1)
        }
        XCTFail(why)
    }

    // shoot keeps a picture of the screen for a person to look at.
    private func shoot(_ name: String) {
        guard let dir = env["PHONE_SHOTS"] else { return }
        shots += 1
        let file = URL(filePath: "\(dir)/\(String(format: "%02d", shots))-\(name).png")
        XCTAssertNoThrow(try XCUIScreen.main.screenshot().pngRepresentation.write(to: file))
    }
}

private extension XCUIElementQuery {
    // saying is the first element whose text has these words in it.
    func saying(_ text: String) -> XCUIElement {
        matching(NSPredicate(format: "label CONTAINS[c] %@", text)).firstMatch
    }
}

private extension XCUIApplication {
    // fields is every text field: one that grows with its text is a text
    // view to the system.
    var fields: XCUIElementQuery {
        descendants(matching: .any).matching(NSPredicate(format: "elementType IN %@", [XCUIElement.ElementType.textField.rawValue, XCUIElement.ElementType.textView.rawValue]))
    }
}

private extension XCUIElement {
    // comes waits for the element. The system's own wait takes a second even
    // for one that is there, so it is asked for only what is not.
    func comes(_ wait: TimeInterval) -> Bool {
        exists || waitForExistence(timeout: wait)
    }

    // press taps an element once it is there and takes a tap.
    func press(_ wait: TimeInterval, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssert(comes(wait), "\(self) never came", file: file, line: line)
        if !isEnabled {
            let ready = XCTNSPredicateExpectation(predicate: NSPredicate(format: "enabled == true"), object: self)
            XCTAssertEqual(XCTWaiter.wait(for: [ready], timeout: wait), .completed, "\(self) stayed disabled", file: file, line: line)
        }
        tap()
    }

    func enter(_ text: String, _ wait: TimeInterval, file: StaticString = #filePath, line: UInt = #line) {
        press(wait, file: file, line: line)
        typeText(text)
    }

    func clear() {
        guard let old = value as? String, !old.isEmpty else { return }
        // At its right edge, so that the cursor lands after the text.
        coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.5)).tap()
        typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: old.count))
    }
}
