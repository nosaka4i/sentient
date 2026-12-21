import XCTest
@testable import SentientCore

final class ActionMapperTests: XCTestCase {
    private let meta = RecordMeta(uuid: "u", sessionId: "s1", timestamp: Date(timeIntervalSince1970: 1000))

    private func run(_ events: [LogEvent]) -> [Action] {
        var m = ActionMapper()
        var out: [Action] = []
        for e in events { out += m.feed(e) }
        return out + m.flush()
    }

    func testWriteCreateAndUpdate() {
        let call = ToolCall(id: "t1", name: "Write", filePath: "/w/a.txt")
        let created = run([.toolCall(call, meta: meta), .toolResult(ToolResult(toolUseId: "t1", isError: false, writeKind: "create"), meta: meta)])
        XCTAssertEqual(created.map(\.kind), [.created])
        XCTAssertEqual(created.first?.subject, "/w/a.txt")
        let updated = run([.toolCall(call, meta: meta), .toolResult(ToolResult(toolUseId: "t1", isError: false, writeKind: "update"), meta: meta)])
        XCTAssertEqual(updated.map(\.kind), [.updated])
    }

    func testAnActionWaitsForItsResult() {
        var m = ActionMapper()
        XCTAssertEqual(m.feed(.toolCall(ToolCall(id: "t1", name: "Read", filePath: "/w/a"), meta: meta)), [])
        let done = m.feed(.toolResult(ToolResult(toolUseId: "t1", isError: false), meta: meta))
        XCTAssertEqual(done.map(\.kind), [.read])
        XCTAssertEqual(done.first?.sessionId, "s1")
        XCTAssertEqual(done.first?.timestamp, Date(timeIntervalSince1970: 1000))
    }

    func testAFailedResultMarksTheActionFailed() {
        let a = run([.toolCall(ToolCall(id: "t1", name: "Edit", filePath: "/w/a"), meta: meta),
                     .toolResult(ToolResult(toolUseId: "t1", isError: true), meta: meta)])
        XCTAssertEqual(a.map(\.failed), [true])
    }

    func testACallWithoutAResultIsFlushedNotFailed() {
        let a = run([.toolCall(ToolCall(id: "t1", name: "WebFetch", url: "https://example.com"), meta: meta)])
        XCTAssertEqual(a.map(\.kind), [.network])
        XCTAssertEqual(a.map(\.failed), [false])
    }

    func testBashBecomesItsPieces() {
        let a = run([.toolCall(ToolCall(id: "t1", name: "Bash", command: "cd x && rm a b"), meta: meta),
                     .toolResult(ToolResult(toolUseId: "t1", isError: false), meta: meta)])
        XCTAssertEqual(a.map(\.kind), [.removed, .removed])
        XCTAssertEqual(a.first?.detail, "cd x && rm a b")
    }

    func testUnrecognizedBashIsRanACommandWithTheText() {
        let a = run([.toolCall(ToolCall(id: "t1", name: "Bash", command: "make build"), meta: meta),
                     .toolResult(ToolResult(toolUseId: "t1", isError: false), meta: meta)])
        XCTAssertEqual(a.map(\.kind), [.ranCommand])
        XCTAssertEqual(a.first?.detail, "make build")
    }

    func testCdAloneGivesNothingButCdThenUnknownIsStillACommand() {
        func bash(_ c: String) -> [Action] {
            run([.toolCall(ToolCall(id: "t1", name: "Bash", command: c), meta: meta),
                 .toolResult(ToolResult(toolUseId: "t1", isError: false), meta: meta)])
        }
        XCTAssertEqual(bash("cd /work/app"), [])
        XCTAssertEqual(bash("cd /work/app && make build").map(\.kind), [.ranCommand])
        XCTAssertEqual(bash("git commit -m x").map(\.kind), [.sourceControl])
    }

    func testConnectorToolsKeepServerAndToolName() {
        let a = run([.toolCall(ToolCall(id: "t1", name: "mcp__claude_ai_Gmail__send_message"), meta: meta),
                     .toolResult(ToolResult(toolUseId: "t1", isError: false), meta: meta)])
        XCTAssertEqual(a.map(\.kind), [.connector])
        XCTAssertEqual(a.first?.connector, "claude_ai_Gmail")
        XCTAssertEqual(a.first?.subject, "send_message")
    }

    func testBookkeepingToolsGiveNothingAndOtherToolsAreUsedTool() {
        XCTAssertEqual(run([.toolCall(ToolCall(id: "t1", name: "TodoWrite"), meta: meta)]), [])
        XCTAssertEqual(run([.toolCall(ToolCall(id: "t1", name: "SomethingNew"), meta: meta)]).map(\.kind), [.usedTool])
    }

    func testAResultWithNoMatchingCallIsIgnored() {
        var m = ActionMapper()
        XCTAssertEqual(m.feed(.toolResult(ToolResult(toolUseId: "nope", isError: false), meta: meta)), [])
    }
}
