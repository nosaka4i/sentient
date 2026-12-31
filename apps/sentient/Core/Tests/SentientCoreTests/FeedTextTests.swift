import XCTest
@testable import SentientCore

final class FeedTextTests: XCTestCase {
    private func row(_ kind: ActionKind, subject: String? = nil, connector: String? = nil, detail: String? = nil, failed: Bool = false) -> FeedRow {
        FeedRow(id: 1, kind: kind, subject: subject, connector: connector, detail: detail, failed: failed,
                timestamp: nil, agent: "claude-code", project: nil, sessionId: "s", promptId: nil, promptText: nil)
    }

    func testFileActionsShowNameAndFolder() {
        let t = row(.created, subject: "/Users/me/Invoices/invoice-march.pdf").text
        XCTAssertEqual(t, FeedText(verb: "Created", detail: "invoice-march.pdf", subtitle: "Invoices", symbol: "plus"))
        XCTAssertEqual(row(.updated, subject: "/a/b/README.md").text.verb, "Updated")
        XCTAssertEqual(row(.removed, subject: "/a/Downloads/x.docx").text.symbol, "trash")
        XCTAssertEqual(row(.read, subject: "/a/b/c.txt").text.symbol, "eye")
    }

    func testMovedShowsWhereItWent() {
        let t = row(.moved, subject: "/Users/me/Invoices/a.pdf").text
        XCTAssertEqual(t.verb, "Moved")
        XCTAssertEqual(t.subtitle, "to Invoices")
    }

    func testAFailedActionShowsTheAttemptWithTheWarningIcon() {
        let t = row(.removed, subject: "/a/Downloads/notes.tmp", failed: true).text
        XCTAssertEqual(t.verb, "Remove")
        XCTAssertEqual(t.symbol, "trash", "a failed row keeps its normal icon; the view adds the failed tag")
        XCTAssertEqual(t.detail, "notes.tmp")
        XCTAssertEqual(row(.created, subject: "/a/b", failed: true).text.verb, "Create")
        XCTAssertEqual(row(.network, subject: "https://x.com", failed: true).text.verb, "Visit")
        XCTAssertEqual(row(.ranCommand, detail: "ls", failed: true).text.verb, "Run a command")
    }

    func testRenameAndMoveNameTheSource() {
        let rename = row(.moved, subject: "/t/hi.txt", detail: "mv /t/hello.txt /t/hi.txt", failed: true).text
        XCTAssertEqual(rename.verb, "Rename")
        XCTAssertEqual(rename.detail, "hello.txt to hi.txt")
        XCTAssertEqual(row(.moved, subject: "hi.txt", detail: "mv hello.txt hi.txt").text.verb, "Renamed")
        let move = row(.moved, subject: "/t/Invoices/a.pdf", detail: "mv /t/a.pdf /t/Invoices/a.pdf").text
        XCTAssertEqual(move.verb, "Moved")
        XCTAssertEqual(move.detail, "a.pdf to Invoices")
        XCTAssertEqual(row(.moved, subject: "/t/x/b.pdf", detail: "mv /t/a.pdf /t/x/b.pdf", failed: true).text.detail, "a.pdf to b.pdf")
        XCTAssertEqual(row(.moved, subject: "/t/x", detail: "mv a b /t/x").text.verb, "Moved", "several sources: no single source to name")
    }

    func testWebVisitShowsSiteAndTheAddressWithoutQuery() {
        let t = row(.network, subject: "https://www.hkma.gov.hk/eng/rates?id=7&token=abc").text
        XCTAssertEqual(t.verb, "Visited")
        XCTAssertEqual(t.detail, "hkma.gov.hk")
        XCTAssertEqual(t.subtitle, "hkma.gov.hk/eng/rates")
        XCTAssertNil(row(.network, subject: "https://example.com/").text.subtitle, "a bare site repeats nothing")
        XCTAssertEqual(row(.network, subject: "git push").text.detail, "git push", "not an address: shown as is")
        XCTAssertNil(row(.network).text.detail)
    }

    func testConnectorAndOtherKinds() {
        let c = row(.connector, subject: "create_event", connector: "claude_ai_Google_Calendar").text
        XCTAssertEqual(c.verb, "Used")
        XCTAssertEqual(c.detail, "Google Calendar")
        XCTAssertEqual(c.subtitle, "create_event")
        XCTAssertEqual(row(.connector, connector: "my-server").text.detail, "my server")
        XCTAssertEqual(row(.appCalled, subject: "Calendar").text, FeedText(verb: "Opened", detail: "Calendar", subtitle: nil, symbol: "macwindow"))
        XCTAssertEqual(row(.sourceControl, subject: "git status").text.detail, "git status")
        XCTAssertEqual(row(.usedTool, subject: "Task").text.detail, "Task")
        let cmd = row(.ranCommand, detail: String(repeating: "x", count: 200)).text
        XCTAssertEqual(cmd.verb, "Ran a command")
        XCTAssertEqual(cmd.subtitle?.count, 80)
    }

    func testPathsWithoutAFolderOrName() {
        XCTAssertNil(row(.created, subject: "").text.detail)
        XCTAssertNil(row(.created, subject: "file.txt").text.subtitle)
        XCTAssertNil(row(.created, subject: "/file.txt").text.subtitle)
    }
}
