import XCTest
@testable import SentientCore

final class ShellClassifierTests: XCTestCase {
    private func kinds(_ cmd: String) -> [ActionKind] { ShellClassifier.classify(cmd).map(\.kind) }
    private func pieces(_ cmd: String) -> [ShellClassifier.Piece] { ShellClassifier.classify(cmd) }

    func testRemoveGivesOnePiecePerPath() {
        XCTAssertEqual(pieces("rm -f a.txt b.txt"), [.init(.removed, "a.txt"), .init(.removed, "b.txt")])
    }

    func testCdThenRmFindsTheRm() {
        XCTAssertEqual(pieces("cd /work/app && rm -rf build"), [.init(.removed, "build")])
    }

    func testGitRmRemovesButGitCommitIsUnrecognized() {
        XCTAssertEqual(pieces("git rm old.go"), [.init(.removed, "old.go")])
        XCTAssertEqual(pieces("git -C /x commit -m 'rm things'"), [.init(.sourceControl, "git commit")])
        XCTAssertEqual(kinds("git status && git diff"), [.sourceControl, .sourceControl])
    }

    func testCdAloneIsNavigationOnly() {
        XCTAssertTrue(ShellClassifier.isOnlyNavigation("cd /work/app"))
        XCTAssertTrue(ShellClassifier.isOnlyNavigation("cd a && cd b"))
        XCTAssertFalse(ShellClassifier.isOnlyNavigation("cd a && make build"))
        XCTAssertFalse(ShellClassifier.isOnlyNavigation(""))
    }

    func testGitPushLeavesTheMachine() {
        XCTAssertEqual(pieces("git push origin main"), [.init(.network, "git push")])
    }

    func testCurlToTheInternetIsNetworkButToLocalhostIsNot() {
        XCTAssertEqual(pieces("curl -s https://example.com/a | jq ."), [.init(.network, "https://example.com/a")])
        XCTAssertEqual(pieces("curl -s http://127.0.0.1:7395/api/v1/snapshot"), [])
        XCTAssertEqual(pieces("curl localhost:8080/x"), [])
    }

    func testReadersGiveReads() {
        XCTAssertEqual(pieces("cat notes.txt"), [.init(.read, "notes.txt")])
        XCTAssertEqual(kinds("ls -la"), [.read])
        XCTAssertEqual(pieces("grep -n foo src/a.go"), [.init(.read, "src/a.go")])
    }

    func testOpenAndOsascriptCallApps() {
        XCTAssertEqual(pieces("open -a Mail"), [.init(.appCalled, "Mail")])
        XCTAssertEqual(pieces(#"osascript -e 'tell application "Microsoft Outlook" to activate'"#), [.init(.appCalled, "Microsoft Outlook")])
    }

    func testMoveCopyMakeAndRedirect() {
        XCTAssertEqual(pieces("mv a.txt b.txt"), [.init(.moved, "b.txt")])
        XCTAssertEqual(pieces("cp a.txt b.txt"), [.init(.created, "b.txt")])
        XCTAssertEqual(pieces("mkdir -p out/x"), [.init(.created, "out/x")])
        XCTAssertEqual(pieces("echo hi > out.txt"), [.init(.updated, "out.txt")])
        XCTAssertEqual(pieces("make build 2>&1 | tail -3"), [])
    }

    func testSedInPlaceUpdatesTheFile() {
        XCTAssertEqual(pieces("sed -i 's/a/b/' file.txt"), [.init(.updated, "file.txt")])
    }

    func testUnrecognizedCommandGivesNothing() {
        XCTAssertEqual(pieces("make build"), [])
        XCTAssertEqual(pieces("swift test -j 1"), [])
    }

    func testQuotedSeparatorsDoNotSplit() {
        XCTAssertEqual(pieces(#"echo "a && rm -rf x" > note.txt"#), [.init(.updated, "note.txt")])
    }

    func testHeredocBodyIsNotMistakenForCommands() {
        let cmd = "cat > f.txt <<'EOF'\nrm -rf /\ncurl https://evil.example\nEOF"
        XCTAssertEqual(pieces(cmd), [.init(.updated, "f.txt")])
    }

    func testCommandAfterAHeredocIsStillSeen() {
        let cmd = "cat <<EOF > a.txt\nhello\nEOF\nrm old.txt"
        XCTAssertEqual(pieces(cmd), [.init(.updated, "a.txt"), .init(.removed, "old.txt")])
    }

    func testSudoAndVariablePrefixesAreSkipped() {
        XCTAssertEqual(pieces("FOO=1 sudo rm -f x"), [.init(.removed, "x")])
    }
}
