import XCTest
@testable import SentientCore

final class AgentLocationsTests: XCTestCase {
    private var root: URL!
    private let fm = FileManager.default

    override func setUpWithError() throws {
        root = fm.temporaryDirectory.appendingPathComponent("locations-\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: root, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws { try? fm.removeItem(at: root) }

    @discardableResult
    private func file(_ name: String, in folder: String, executable: Bool) throws -> URL {
        let dir = root.appendingPathComponent(folder, isDirectory: true)
        try fm.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appendingPathComponent(name)
        try Data("#!/bin/sh\n".utf8).write(to: url)
        try fm.setAttributes([.posixPermissions: executable ? 0o755 : 0o644], ofItemAtPath: url.path)
        return url
    }

    func testProgramNamesAndFolders() {
        XCTAssertEqual(AgentLocations.programName(for: "claude-code"), "claude")
        XCTAssertEqual(AgentLocations.programName(for: "codex"), "codex")
        XCTAssertNil(AgentLocations.programName(for: "other"))
        XCTAssertEqual(AgentLocations.dataFolderName(for: "codex"), ".codex")
        XCTAssertEqual(AgentLocations.logsFolderName(for: "claude-code"), "projects")
    }

    func testTheHomeBasedPlacesAreChecked() {
        let home = URL(fileURLWithPath: "/Users/someone", isDirectory: true)
        let paths = AgentLocations.programFolders(home: home).map(\.path)
        XCTAssertTrue(paths.contains("/Users/someone/.local/bin"))
        XCTAssertTrue(paths.contains("/opt/homebrew/bin"))
        XCTAssertTrue(paths.contains("/Users/someone/.npm-global/bin"))
    }

    func testFindsTheFirstExecutableByNameAndSkipsOthers() throws {
        let plain = try file("claude", in: "a", executable: false)      // not executable: skipped
        let good = try file("claude", in: "b", executable: true)
        try file("claude", in: "c", executable: true)                    // later place, never reached
        let folders = ["a", "b", "c"].map { root.appendingPathComponent($0, isDirectory: true) }
        XCTAssertEqual(AgentLocations.findProgram(named: "claude", in: folders)?.path, good.path)
        XCTAssertNotEqual(AgentLocations.findProgram(named: "claude", in: folders)?.path, plain.path)
        XCTAssertNil(AgentLocations.findProgram(named: "codex", in: folders))
    }

    func testADirectoryCalledClaudeIsNotTheProgram() throws {
        try fm.createDirectory(at: root.appendingPathComponent("a/claude", isDirectory: true), withIntermediateDirectories: true)
        XCTAssertNil(AgentLocations.findProgram(named: "claude", in: [root.appendingPathComponent("a", isDirectory: true)]))
    }

    func testAPickedProgramMustHaveTheRightNameAndBeExecutable() throws {
        let good = try file("codex", in: "x", executable: true)
        let wrongName = try file("notcodex", in: "x", executable: true)
        let notExec = try file("codex", in: "y", executable: false)
        XCTAssertTrue(AgentLocations.acceptsProgram(good, for: "codex"))
        XCTAssertFalse(AgentLocations.acceptsProgram(good, for: "claude-code"), "the name belongs to another agent")
        XCTAssertFalse(AgentLocations.acceptsProgram(wrongName, for: "codex"))
        XCTAssertFalse(AgentLocations.acceptsProgram(notExec, for: "codex"))
        XCTAssertFalse(AgentLocations.acceptsProgram(root.appendingPathComponent("missing"), for: "codex"))
    }

    func testADataFolderIsAcceptedByItsNameOrByHoldingTheLogsFolder() throws {
        let byName = root.appendingPathComponent(".claude", isDirectory: true)
        try fm.createDirectory(at: byName, withIntermediateDirectories: true)
        XCTAssertTrue(AgentLocations.acceptsDataFolder(byName, for: "claude-code"), "a fresh install has the name but no logs yet")

        let custom = root.appendingPathComponent("my-claude", isDirectory: true)
        try fm.createDirectory(at: custom.appendingPathComponent("projects"), withIntermediateDirectories: true)
        XCTAssertTrue(AgentLocations.acceptsDataFolder(custom, for: "claude-code"))

        let random = root.appendingPathComponent("Documents", isDirectory: true)
        try fm.createDirectory(at: random, withIntermediateDirectories: true)
        XCTAssertFalse(AgentLocations.acceptsDataFolder(random, for: "claude-code"))
        XCTAssertFalse(AgentLocations.acceptsDataFolder(custom, for: "codex"), "projects/ is Claude Code's, not Codex's")
        XCTAssertFalse(AgentLocations.acceptsDataFolder(root.appendingPathComponent("missing"), for: "codex"))
    }

    func testInstallStates() {
        XCTAssertEqual(AgentInstallState.of(programFound: false, dataFolderFound: false), .notInstalled)
        XCTAssertEqual(AgentInstallState.of(programFound: true, dataFolderFound: false), .installedNotUsed)
        XCTAssertEqual(AgentInstallState.of(programFound: true, dataFolderFound: true), .ready)
        XCTAssertEqual(AgentInstallState.of(programFound: false, dataFolderFound: true), .notInstalled,
                       "leftover logs do not make it installed: the program is needed")
    }
}
