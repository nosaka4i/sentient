import XCTest
@testable import SentientCore

// Fixture lines are hand-written in the shapes real Claude Code logs use; none is real user content.
final class ClaudeCodeParserTests: XCTestCase {
    private func parse(_ json: String) -> [LogEvent] {
        ClaudeCodeParser.parse(line: Data(json.utf8))
    }

    func testPromptIsAUserRecordWithStringContent() {
        let events = parse(#"{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/work/app","timestamp":"2026-12-08T13:21:47.051Z","isSidechain":false,"message":{"role":"user","content":"tidy up my downloads"}}"#)
        guard case let .prompt(text, meta) = events.first else { return XCTFail("not a prompt: \(events)") }
        XCTAssertEqual(text, "tidy up my downloads")
        XCTAssertEqual(meta.sessionId, "s1")
        XCTAssertEqual(meta.cwd, "/work/app")
        XCTAssertFalse(meta.isSidechain)
        XCTAssertNotNil(meta.timestamp)
        XCTAssertEqual(events.count, 1)
    }

    func testMetaUserRecordIsNotAPrompt() {
        let events = parse(#"{"type":"user","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>x</local-command-caveat>"}}"#)
        XCTAssertEqual(events, [.ignored(type: "user-meta")])
    }

    func testTheSummaryWrittenByCompactIsNotAPrompt() {
        let events = parse(#"{"type":"user","isCompactSummary":true,"sessionId":"s1","message":{"role":"user","content":"This session is being continued from a previous conversation. Summary: ..."}}"#)
        XCTAssertEqual(events, [.ignored(type: "user-compact-summary")])
    }

    func testAssistantToolCallsBecomeOneEventEach() {
        let events = parse(#"{"type":"assistant","uuid":"a1","sessionId":"s1","message":{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"rm -f old.txt","description":"x"}},{"type":"tool_use","id":"t2","name":"Write","input":{"file_path":"/work/a.txt","content":"hi"}}]}}"#)
        XCTAssertEqual(events.count, 2)
        guard case let .toolCall(bash, _) = events[0], case let .toolCall(write, _) = events[1] else { return XCTFail("\(events)") }
        XCTAssertEqual(bash.id, "t1")
        XCTAssertEqual(bash.name, "Bash")
        XCTAssertEqual(bash.command, "rm -f old.txt")
        XCTAssertEqual(write.filePath, "/work/a.txt")
    }

    func testAssistantWithOnlyTextHasNothingToShow() {
        let events = parse(#"{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}"#)
        XCTAssertEqual(events, [.ignored(type: "assistant")])
    }

    func testToolResultCarriesErrorFlagAndWriteKind() {
        let events = parse(#"{"type":"user","uuid":"u2","sessionId":"s1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"File created successfully","is_error":false}]},"toolUseResult":{"type":"create","filePath":"/work/a.txt"}}"#)
        guard case let .toolResult(r, _) = events.first else { return XCTFail("\(events)") }
        XCTAssertEqual(r.toolUseId, "t2")
        XCTAssertFalse(r.isError)
        XCTAssertEqual(r.writeKind, "create")
    }

    func testFailedToolResultIsAnError() {
        let events = parse(#"{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"boom","is_error":true}]}}"#)
        guard case let .toolResult(r, _) = events.first else { return XCTFail("\(events)") }
        XCTAssertTrue(r.isError)
    }

    func testTurnDurationEndsATurn() {
        let events = parse(#"{"type":"system","subtype":"turn_duration","durationMs":3454,"sessionId":"s1","timestamp":"2026-12-08T13:21:47.051Z"}"#)
        guard case let .turnEnd(ms, meta) = events.first else { return XCTFail("\(events)") }
        XCTAssertEqual(ms, 3454)
        XCTAssertEqual(meta.sessionId, "s1")
    }

    func testBookkeepingRecordsAreIgnoredButNewTypesAreUnknown() {
        XCTAssertEqual(parse(#"{"type":"atis-latch","atis":""}"#), [.ignored(type: "atis-latch")])
        XCTAssertEqual(parse(#"{"type":"brand-new-thing"}"#), [.unknown(type: "brand-new-thing")])
    }

    func testAHalfWrittenLineIsMalformedNotACrash() {
        XCTAssertEqual(parse(#"{"type":"user","message":{"role":"us"#), [.malformed])
        XCTAssertEqual(parse(""), [.malformed])
    }

    func testTimestampWithoutFractionStillParses() {
        let events = parse(#"{"type":"user","timestamp":"2026-12-08T13:21:47Z","message":{"role":"user","content":"hi"}}"#)
        guard case let .prompt(_, meta) = events.first else { return XCTFail("\(events)") }
        XCTAssertNotNil(meta.timestamp)
    }
}
