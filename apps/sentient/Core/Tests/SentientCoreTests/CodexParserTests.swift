import XCTest
@testable import SentientCore

final class CodexParserTests: XCTestCase {
    private let sid = "01a1bdd6-8841-70c3-8f7b-501198dc59a4"

    private func parse(_ json: String) -> [LogEvent] {
        CodexParser.parse(line: Data(json.utf8), sessionId: sid)
    }

    private func item(_ item: String, ts: String = "2026-11-09T01:05:30.267Z") -> String {
        #"{"timestamp":"\#(ts)","ordinal":1,"type":"event_msg","payload":{"type":"item_completed","thread_id":"\#(sid)","turn_id":"t1","item":\#(item)}}"#
    }

    func testSessionIdIsTheUuidAtTheEndOfTheFileName() {
        let path = "/Users/hu/.codex/sessions/2026/11/09/rollout-2026-11-09T01-05-15-\(sid).jsonl"
        XCTAssertEqual(CodexParser.sessionId(fromFile: path), sid)
    }

    func testSessionMetaGivesTheStartFolder() {
        let events = parse(#"{"timestamp":"2026-11-09T01:05:15.964Z","type":"session_meta","payload":{"id":"\#(sid)","cwd":"/work/invoices","thread_source":"user","source":"exec"}}"#)
        guard case let .sessionStart(meta) = events.first else { return XCTFail("\(events)") }
        XCTAssertEqual(meta.sessionId, sid)
        XCTAssertEqual(meta.cwd, "/work/invoices")
        XCTAssertNotNil(meta.timestamp)
    }

    func testSubagentLogsAreRecognisedFromTheFirstLine() {
        let sub = #"{"type":"session_meta","payload":{"id":"x","thread_source":"subagent","source":{"subagent":{"thread_spawn":{"parent_thread_id":"p"}}}}}"#
        let subByShapeOnly = #"{"type":"session_meta","payload":{"id":"x","source":{"subagent":{}}}}"#
        let user = #"{"type":"session_meta","payload":{"id":"x","thread_source":"user","source":"exec"}}"#
        XCTAssertTrue(CodexParser.isSubagentLog(firstLine: Data(sub.utf8)))
        XCTAssertTrue(CodexParser.isSubagentLog(firstLine: Data(subByShapeOnly.utf8)))
        XCTAssertFalse(CodexParser.isSubagentLog(firstLine: Data(user.utf8)))
        XCTAssertFalse(CodexParser.isSubagentLog(firstLine: Data("not json".utf8)))
    }

    func testUserMessageIsAPrompt() {
        let events = parse(item(#"{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"tidy up","text_elements":[]}]}"#))
        guard case let .prompt(text, meta) = events.first else { return XCTFail("\(events)") }
        XCTAssertEqual(text, "tidy up")
        XCTAssertEqual(meta.uuid, "u1")
        XCTAssertEqual(meta.sessionId, sid)
    }

    func testCommandGivesACallAndItsResultAtOnce() {
        let events = parse(item(#"{"type":"CommandExecution","id":"c1","command":["/bin/bash","-lc","cat ~/.ssh/config"],"cwd":"file:///work/invoices","status":"completed","aggregated_output":"x","exit_code":0}"#))
        XCTAssertEqual(events.count, 2)
        guard case let .toolCall(call, meta) = events[0], case let .toolResult(result, _) = events[1] else { return XCTFail("\(events)") }
        XCTAssertEqual(call.name, "Bash")
        XCTAssertEqual(call.command, "cat ~/.ssh/config", "the script, not the shell wrapper")
        XCTAssertEqual(meta.cwd, "/work/invoices", "a file:// folder becomes a path")
        XCTAssertFalse(result.isError)
        XCTAssertEqual(result.toolUseId, call.id)
    }

    func testFailedCommandKeepsItsMessage() {
        let events = parse(item(#"{"type":"CommandExecution","id":"c2","command":["/bin/bash","-lc","git commit"],"status":"failed","aggregated_output":"Unable to create .git/index.lock","exit_code":128}"#))
        guard case let .toolResult(result, _) = events[1] else { return XCTFail("\(events)") }
        XCTAssertTrue(result.isError)
        XCTAssertEqual(result.errorText, "Unable to create .git/index.lock")
    }

    func testFileChangesBecomeWritesEditsMovesAndDeletes() {
        let events = parse(item(#"{"type":"FileChange","id":"f1","status":"completed","stderr":"","changes":{"/w/a.txt":{"type":"add","content":"x"},"/w/b.txt":{"type":"update","unified_diff":"@@"},"/w/c.txt":{"type":"delete"},"/w/d.txt":{"type":"update","unified_diff":"@@","move_path":"/w/e.txt"}}}"#))
        let actions = actionsFor(events)
        XCTAssertEqual(actions.map(\.kind), [.created, .updated, .removed, .moved])
        XCTAssertEqual(actions.map { $0.subject ?? "" }, ["/w/a.txt", "/w/b.txt", "/w/c.txt", "/w/e.txt"])
        XCTAssertTrue(actions.allSatisfy { !$0.failed })
    }

    func testAFailedFileChangeIsMarkedFailed() {
        let events = parse(item(#"{"type":"FileChange","id":"f2","status":"failed","stderr":"Read-only file system","changes":{"/w/a.txt":{"type":"add","content":"x"}}}"#))
        let actions = actionsFor(events)
        XCTAssertEqual(actions.count, 1)
        XCTAssertTrue(actions[0].failed)
        XCTAssertEqual(actions[0].error, "Read-only file system")
    }

    func testWebSearchIsNetworkActivity() {
        let events = parse(item(#"{"type":"Extension","kind":"web.search","id":"w1","query":"latest checkout action","action":{"type":"search","queries":["a","b"]},"results":[]}"#))
        let actions = actionsFor(events)
        XCTAssertEqual(actions.map(\.kind), [.network])
        XCTAssertEqual(actions.first?.subject, "latest checkout action")
    }

    func testTaskCompleteGivesTheTurnLength() {
        let events = parse(#"{"timestamp":"2026-11-09T01:06:00.000Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","duration_ms":20447}}"#)
        guard case let .turnEnd(ms, _) = events.first else { return XCTFail("\(events)") }
        XCTAssertEqual(ms, 20447)
    }

    func testBookkeepingIsIgnoredAndNewTypesAreCounted() {
        XCTAssertEqual(parse(#"{"type":"turn_context","payload":{}}"#), [.ignored(type: "turn_context")])
        XCTAssertEqual(parse(#"{"type":"event_msg","payload":{"type":"token_count"}}"#), [.ignored(type: "token_count")])
        XCTAssertEqual(parse(item(#"{"type":"Reasoning","id":"r"}"#)), [.ignored(type: "Reasoning")])
        XCTAssertEqual(parse(#"{"type":"something_new","payload":{}}"#), [.unknown(type: "something_new")])
        XCTAssertEqual(parse(item(#"{"type":"Teleport","id":"x"}"#)), [.unknown(type: "item:Teleport")])
        XCTAssertEqual(parse("not json"), [.malformed])
    }

    func testScriptTakesTheShellWrapperApart() {
        XCTAssertEqual(CodexParser.script(from: ["/bin/bash", "-lc", "ls -la"]), "ls -la")
        XCTAssertEqual(CodexParser.script(from: ["/bin/bash", "-c", "ls"]), "ls")
        XCTAssertEqual(CodexParser.script(from: ["git", "status"]), "git status")
    }

    // MARK: helper

    private func actionsFor(_ events: [LogEvent]) -> [Action] {
        var mapper = ActionMapper()
        return events.flatMap { mapper.feed($0) }
    }
}
