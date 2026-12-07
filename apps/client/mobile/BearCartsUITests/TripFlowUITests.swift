import XCTest

/// Walks the main flows the way a person would. Set SCREENSHOT_DIR (as TEST_RUNNER_SCREENSHOT_DIR
/// when running xcodebuild) to also save a screenshot of each step there.
@MainActor
final class TripFlowUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() async throws {
        continueAfterFailure = false
        app = XCUIApplication()
        // Real-time speed, so each step stays on screen long enough to check.
        app.launchArguments += ["-sim", "1"]
        // Most tests start signed in; the account test signs in itself.
        let signedOut = name.contains("testSignInEditAndSignOut")
        app.launchArguments += ["-auth", signedOut ? "signedOut" : "signedIn"]
        app.launch()
    }

    func testSignInEditAndSignOut() throws {
        let signIn = app.buttons["Continue with Google"]
        XCTAssert(signIn.waitForExistence(timeout: 10))
        snap("welcome")
        signIn.tap()

        let accountButton = app.buttons["Account"]
        XCTAssert(accountButton.waitForExistence(timeout: 10))
        accountButton.tap()

        let nameField = app.textFields["Name"]
        XCTAssert(nameField.waitForExistence(timeout: 5))
        snap("account")
        nameField.tap()
        nameField.buttons["Clear text"].tap()
        // A blank name can't be saved.
        XCTAssert(app.staticTexts["Add the name your orders are under."].waitForExistence(timeout: 3))
        XCTAssertFalse(app.buttons["Done"].isEnabled)
        nameField.typeText("Alex B")
        let phone = app.textFields["Phone"]
        phone.tap()
        phone.typeText("555")
        // Nor can a short phone number.
        XCTAssert(app.staticTexts["Enter a 10-digit US phone number, or leave it blank."].waitForExistence(timeout: 3))
        XCTAssertFalse(app.buttons["Done"].isEnabled)
        phone.buttons["Clear text"].tap()
        phone.typeText("3145550123")
        XCTAssert(app.buttons["Done"].isEnabled)
        snap("account-edited")
        app.buttons["Done"].tap()

        // The order form starts with the new name.
        app.textFields["Pickup"].tap()
        app.textFields["Pickup"].typeText("duc")
        app.buttons.containing(.staticText, identifier: "Danforth University Center").firstMatch.tap()
        app.textFields["Drop-off"].typeText("olin lib")
        app.buttons.containing(.staticText, identifier: "Olin Library").firstMatch.tap()
        XCTAssert(app.buttons["Request cart"].waitForExistence(timeout: 5))
        XCTAssertEqual(app.textFields["Name"].value as? String, "Alex B")

        accountButton.tap()
        XCTAssertEqual(app.textFields["Phone"].value as? String, "(314) 555-0123")
        app.buttons["Sign Out"].tap()
        app.sheets.buttons["Sign Out"].firstMatch.tap()
        XCTAssert(app.buttons["Continue with Google"].waitForExistence(timeout: 5))
    }

    func testSearchForBothEnds() throws {
        let pickup = app.textFields["Pickup"]
        XCTAssert(pickup.waitForExistence(timeout: 10))
        pickup.tap()
        pickup.typeText("ibbys")
        let duc = app.buttons.containing(.staticText, identifier: "Danforth University Center").firstMatch
        XCTAssert(duc.waitForExistence(timeout: 5))
        snap("search-pickup")
        duc.tap()

        // Search moves straight on to the drop-off.
        app.textFields["Drop-off"].typeText("olin lib")
        let olin = app.buttons.containing(.staticText, identifier: "Olin Library").firstMatch
        XCTAssert(olin.waitForExistence(timeout: 5))
        snap("search-dropoff")
        olin.tap()

        XCTAssert(app.buttons["Request cart"].waitForExistence(timeout: 5))
        XCTAssert(app.staticTexts["Your order at DUC"].exists)
        snap("review")

        // Order details are required.
        app.textFields["Order number"].tap()
        app.textFields["Order number"].typeText("#48213")
        let name = app.textFields["Name"]
        name.tap()
        if let current = name.value as? String, !current.isEmpty {
            name.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: current.count))
        }
        name.typeText("Sam")
        app.buttons["Request cart"].tap()
        XCTAssert(app.staticTexts["Finding a cart"].waitForExistence(timeout: 5))
        XCTAssert(app.buttons["Cancel request"].waitForExistence(timeout: 5))
        snap("tracking")

        app.buttons["Cancel request"].tap()
        XCTAssert(app.buttons["Request cart"].waitForExistence(timeout: 5))
    }

    func testTappingAPinOpensItsCard() throws {
        let bauer = app.descendants(matching: .any)["Bauer Hall"].firstMatch
        XCTAssert(bauer.waitForExistence(timeout: 10))
        bauer.tap()
        let pickHere = app.buttons["Pick up here"]
        XCTAssert(pickHere.waitForExistence(timeout: 5))
        snap("place-card")
        pickHere.tap()
        XCTAssertEqual(app.textFields["Pickup"].value as? String, "Bauer Hall")
        XCTAssert(app.staticTexts["Where should it go?"].exists)
        snap("after-pin")
    }

    private func snap(_ name: String) {
        let shot = XCUIScreen.main.screenshot()
        let attachment = XCTAttachment(screenshot: shot)
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
        if let dir = ProcessInfo.processInfo.environment["SCREENSHOT_DIR"] {
            try? shot.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }
}
