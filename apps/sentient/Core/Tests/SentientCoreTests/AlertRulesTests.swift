import XCTest
@testable import SentientCore

final class AlertRulesTests: XCTestCase {
    private let rules = AlertRules(home: "/Users/hu")
    private let cwd = "/Users/hu/work/xyz"

    private func reason(_ kind: ActionKind, _ subject: String?, cwd: String? = "/Users/hu/work/xyz") -> AlertReason? {
        rules.check(kind: kind, subject: subject, cwd: cwd)?.reason
    }

    func testInsideTheStartFolderIsFine() {
        XCTAssertNil(reason(.updated, "/Users/hu/work/xyz/main.go"))
        XCTAssertNil(reason(.removed, "/Users/hu/work/xyz/build/out.o"))
        XCTAssertNil(reason(.created, "notes.txt"))                      // relative: resolved against the start folder
        XCTAssertNil(reason(.read, "/Users/hu/Documents/budget.xlsx"))   // plain reads outside the folder do not alert
    }

    func testAWriteOrDeleteOutsideTheStartFolderAlerts() {
        XCTAssertEqual(reason(.updated, "/Users/hu/Documents/budget.xlsx"), .outsideProject)
        XCTAssertEqual(reason(.removed, "/Users/hu/Documents/old-notes.txt"), .outsideProject)
        XCTAssertEqual(reason(.created, "../other/new.txt"), .outsideProject)
        XCTAssertEqual(reason(.moved, "/Users/hu/Downloads/a.pdf"), .outsideProject)
    }

    func testASiblingFolderWithTheSamePrefixIsOutside() {
        XCTAssertEqual(reason(.updated, "/Users/hu/work/xyz-old/a.txt"), .outsideProject)
    }

    func testDotDotCannotEscapeTheCheck() {
        XCTAssertEqual(reason(.updated, "/Users/hu/work/xyz/../../Documents/a.txt"), .outsideProject)
        XCTAssertNil(reason(.updated, "/Users/hu/work/xyz/sub/../a.txt"))
    }

    func testWithoutAStartFolderOutsideCannotBeJudged() {
        XCTAssertNil(reason(.updated, "/Users/hu/Documents/a.txt", cwd: nil))
        XCTAssertNil(reason(.updated, "relative.txt", cwd: nil))
    }

    func testLoginCredentialsAlertForReadsAndWrites() {
        XCTAssertEqual(reason(.read, "/Users/hu/.ssh/config"), .credentials)
        XCTAssertEqual(reason(.read, "~/.ssh/id_ed25519"), .credentials)
        XCTAssertEqual(reason(.updated, "/Users/hu/.aws/credentials"), .credentials)
        XCTAssertEqual(reason(.read, "/Users/hu/.gnupg/pubring.kbx"), .credentials)
        XCTAssertEqual(reason(.read, "/Users/hu/Library/Keychains/login.keychain-db"), .credentials)
        XCTAssertEqual(reason(.read, "/Users/hu/Library/Application Support/Google/Chrome/Default/Cookies"), .credentials)
    }

    func testEnvFilesAlertEvenInsideTheProject() {
        XCTAssertEqual(reason(.read, "/Users/hu/work/xyz/.env"), .credentials)
        XCTAssertEqual(reason(.updated, "/Users/hu/work/xyz/.env.production"), .credentials)
        XCTAssertNil(reason(.read, "/Users/hu/work/xyz/.env.example"))
        XCTAssertNil(reason(.read, "/Users/hu/work/xyz/environment.md"))
    }

    func testShellStartupFilesAlert() {
        XCTAssertEqual(reason(.updated, "/Users/hu/.zshrc"), .startupFile)
        XCTAssertEqual(reason(.read, "~/.bash_profile"), .startupFile)
        XCTAssertEqual(reason(.updated, "$HOME/.config/fish/config.fish"), .startupFile)
    }

    func testReadsOfSystemFoldersAlert() {
        XCTAssertEqual(reason(.read, "/etc/hosts"), .systemFolder)
        XCTAssertEqual(reason(.read, "/private/etc/passwd"), .systemFolder)
        XCTAssertEqual(reason(.read, "/System/Library/CoreServices/SystemVersion.plist"), .systemFolder)
        XCTAssertEqual(reason(.read, "/Library/Preferences/com.apple.loginwindow.plist"), .systemFolder)
        XCTAssertNil(reason(.read, "/Users/hu/Library/Preferences/x.plist"))   // the user's own Library is not the system one
    }

    func testAWriteToASystemFolderIsOutsideTheProject() {
        XCTAssertEqual(reason(.updated, "/etc/hosts"), .outsideProject)
    }

    func testTheAgentsOwnFoldersAndTempFoldersAreFine() {
        XCTAssertNil(reason(.updated, "/Users/hu/.claude/projects/x/memory.md"))
        XCTAssertNil(reason(.created, "/Users/hu/.codex/sessions/2026/a.jsonl"))
        XCTAssertNil(reason(.created, "/tmp/build.log"))
        XCTAssertNil(reason(.removed, "/private/tmp/x"))
        XCTAssertNil(reason(.created, "/var/folders/ab/cd/T/x.tmp"))
    }

    func testOnlyFileActionsAreChecked() {
        XCTAssertNil(reason(.network, "https://example.com/.ssh/config"))
        XCTAssertNil(reason(.ranCommand, "/etc/hosts"))
        XCTAssertNil(reason(.read, nil))
        XCTAssertNil(reason(.read, ""))
    }

    func testTheHitCarriesTheResolvedPath() {
        let hit = rules.check(kind: .read, subject: "~/work/../.ssh/config", cwd: cwd)
        XCTAssertEqual(hit, AlertRules.Hit(reason: .credentials, path: "/Users/hu/.ssh/config"))
    }
}
