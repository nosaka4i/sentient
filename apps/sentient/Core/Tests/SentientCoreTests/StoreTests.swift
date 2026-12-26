import XCTest
@testable import SentientCore

final class StoreTests: XCTestCase {
    // Fixture lines in the shapes real Claude Code logs use; none is real user content.
    private func prompt(_ text: String, uuid: String = "u1", session: String = "s1", ts: String, cwd: String = "/work/invoices") -> String {
        #"{"type":"user","uuid":"\#(uuid)","sessionId":"\#(session)","cwd":"\#(cwd)","timestamp":"\#(ts)","isSidechain":false,"message":{"role":"user","content":"\#(text)"}}"#
    }
    private func call(_ id: String, _ name: String, input: String, session: String = "s1", ts: String) -> String {
        #"{"type":"assistant","uuid":"a-\#(id)","sessionId":"\#(session)","cwd":"/work/invoices","timestamp":"\#(ts)","message":{"role":"assistant","content":[{"type":"tool_use","id":"\#(id)","name":"\#(name)","input":\#(input)}]}}"#
    }
    private func result(_ id: String, error: Bool = false, kind: String? = nil, session: String = "s1", ts: String) -> String {
        let extra = kind.map { #","toolUseResult":{"type":"\#($0)"}"# } ?? ""
        return #"{"type":"user","uuid":"r-\#(id)","sessionId":"\#(session)","timestamp":"\#(ts)","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"\#(id)","content":"x","is_error":\#(error)}]}\#(extra)}"#
    }
    private func turnEnd(_ ms: Int, session: String = "s1", ts: String) -> String {
        #"{"type":"system","subtype":"turn_duration","durationMs":\#(ms),"sessionId":"\#(session)","timestamp":"\#(ts)"}"#
    }

    private func lines(_ strings: [String]) -> [Store.LogLine] {
        var offset = 0
        return strings.map { s in
            defer { offset += s.utf8.count + 1 }
            return Store.LogLine(offset: offset, data: Data(s.utf8))
        }
    }
    private func size(_ strings: [String]) -> Int { strings.reduce(0) { $0 + $1.utf8.count + 1 } }

    private let day = Date(timeIntervalSince1970: 0)   // everything in fixtures is after this

    private var sample: [String] {
        [
            prompt("tidy up my downloads", ts: "2026-12-21T09:00:00.000Z"),
            call("t1", "Write", input: #"{"file_path":"/work/invoices/a.txt","content":"x"}"#, ts: "2026-12-21T09:00:01.000Z"),
            result("t1", kind: "create", ts: "2026-12-21T09:00:02.000Z"),
            call("t2", "Bash", input: #"{"command":"rm -f old1.txt old2.txt"}"#, ts: "2026-12-21T09:00:03.000Z"),
            result("t2", ts: "2026-12-21T09:00:04.000Z"),
            call("t3", "Read", input: #"{"file_path":"/work/invoices/b.txt"}"#, ts: "2026-12-21T09:00:05.000Z"),
            result("t3", error: true, ts: "2026-12-21T09:00:06.000Z"),
            turnEnd(682_000, ts: "2026-12-21T09:11:22.000Z"),
            #"{"type":"atis-latch","atis":""}"#,
        ]
    }

    func testIngestBuildsTilesCardsAndSessions() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))

        let tiles = try store.tiles(since: day)
        XCTAssertEqual(tiles[.created], 1)
        XCTAssertEqual(tiles[.removed], 2)
        XCTAssertNil(tiles[.read], "a failed read is not counted")

        let cards = try store.prompts(since: day)
        XCTAssertEqual(cards.count, 1)
        XCTAssertEqual(cards[0].text, "tidy up my downloads")
        XCTAssertEqual(cards[0].durationMs, 682_000)
        XCTAssertEqual(cards[0].project, "invoices")
        XCTAssertEqual(cards[0].chips[.created], 1)
        XCTAssertEqual(cards[0].chips[.removed], 2)
        XCTAssertEqual(cards[0].failedCount, 1)

        let sessions = try store.sessions(since: day)
        XCTAssertEqual(sessions.count, 1)
        XCTAssertEqual(sessions[0].promptCount, 1)
        XCTAssertEqual(sessions[0].chips[.removed], 2)
    }

    func testFeedListsActionsNewestFirstWithPromptAndAgent() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))

        let feed = try store.feed(since: nil)
        XCTAssertEqual(feed.count, 3, "the failed read is left out by default")
        XCTAssertEqual(feed.map(\.kind), [.removed, .removed, .created])
        XCTAssertEqual(feed[2].subject, "/work/invoices/a.txt")
        XCTAssertEqual(feed[2].agent, "claude-code")
        XCTAssertEqual(feed[2].project, "invoices")
        XCTAssertEqual(feed[2].promptText, "tidy up my downloads")
        XCTAssertNotNil(feed[2].timestamp)

        XCTAssertEqual(try store.feed(since: nil, includeReads: true).count, 4)
        XCTAssertTrue(try store.feed(since: nil, includeReads: true).contains { $0.kind == .read && $0.failed })
        XCTAssertEqual(try store.feed(since: nil, agent: "codex").count, 0)
        XCTAssertEqual(try store.feed(since: nil, agent: "claude-code").count, 3)
        XCTAssertEqual(try store.feed(since: Date(timeIntervalSinceNow: 3600)).count, 0, "nothing after a future time")
        XCTAssertEqual(try store.feed(since: nil, limit: 1).count, 1)
    }

    func testPromptsAndSessionsFilterByAgentSessionAndPeriod() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))

        let cards = try store.prompts(since: nil)
        XCTAssertEqual(cards.count, 1)
        XCTAssertEqual(cards[0].agent, "claude-code")
        XCTAssertEqual(try store.prompts(since: nil, agent: "claude-code").count, 1)
        XCTAssertEqual(try store.prompts(since: nil, agent: "codex").count, 0)
        XCTAssertEqual(try store.prompts(since: nil, sessionId: "s1").count, 1)
        XCTAssertEqual(try store.prompts(since: nil, sessionId: "other").count, 0)
        XCTAssertEqual(try store.prompts(since: Date(timeIntervalSinceNow: 3600)).count, 0)

        let sessions = try store.sessions(since: nil)
        XCTAssertEqual(sessions.count, 1)
        XCTAssertEqual(sessions[0].failedCount, 1, "the failed read")
        XCTAssertEqual(sessions[0].chips[.removed], 2)
        XCTAssertEqual(try store.sessions(since: nil, agent: "codex").count, 0)
        XCTAssertEqual(try store.sessions(since: nil, agent: "claude-code").count, 1)
    }

    func testAFailedActionKeepsWhatTheToolSaidWentWrong() throws {
        let store = try Store(path: nil)
        let blocks = #"{"type":"user","uuid":"r-t1","sessionId":"s1","timestamp":"2026-12-21T09:00:02.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"Not run · auto mode's check had no usable answer"}],"is_error":true}]}}"#
        let plain = #"{"type":"user","uuid":"r-t2","sessionId":"s1","timestamp":"2026-12-21T09:00:04.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"mv: rename a to b: No such file or directory","is_error":true}]}}"#
        let empty = #"{"type":"user","uuid":"r-t3","sessionId":"s1","timestamp":"2026-12-21T09:00:06.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t3","content":"","is_error":true}]}}"#
        let all = [
            prompt("rename it", ts: "2026-12-21T09:00:00.000Z"),
            call("t1", "Bash", input: #"{"command":"mv a.txt b.txt"}"#, ts: "2026-12-21T09:00:01.000Z"), blocks,
            call("t2", "Bash", input: #"{"command":"mv a b"}"#, ts: "2026-12-21T09:00:03.000Z"), plain,
            call("t3", "Bash", input: #"{"command":"mv c d"}"#, ts: "2026-12-21T09:00:05.000Z"), empty,
            call("t4", "Bash", input: #"{"command":"mv e f"}"#, ts: "2026-12-21T09:00:07.000Z"),
            result("t4", ts: "2026-12-21T09:00:08.000Z"),
        ]
        try store.ingest(file: "f1", lines: lines(all), newOffset: size(all))

        let feed = try store.feed(since: nil)   // newest first: t4, t3, t2, t1
        XCTAssertEqual(feed.count, 4)
        XCTAssertNil(feed[0].error, "a successful action has no error")
        XCTAssertTrue(feed[1].failed)
        XCTAssertNil(feed[1].error, "an empty message is not kept")
        XCTAssertEqual(feed[2].error, "mv: rename a to b: No such file or directory", "string content")
        XCTAssertEqual(feed[3].error, "Not run · auto mode's check had no usable answer", "a list of text blocks")
    }

    func testAnOverlongErrorIsShortened() throws {
        let store = try Store(path: nil)
        let long = String(repeating: "x", count: 900)
        let res = #"{"type":"user","uuid":"r-t1","sessionId":"s1","timestamp":"2026-12-21T09:00:02.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"\#(long)","is_error":true}]}}"#
        let all = [prompt("go", ts: "2026-12-21T09:00:00.000Z"),
                   call("t1", "Bash", input: #"{"command":"mv a b"}"#, ts: "2026-12-21T09:00:01.000Z"), res]
        try store.ingest(file: "f1", lines: lines(all), newOffset: size(all))
        XCTAssertEqual(try store.feed(since: nil).first?.error?.count, 500)
    }

    func testActionsForPromptAndAgentList() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))
        let promptId = try XCTUnwrap(try store.feed(since: nil).first?.promptId)
        let all = try store.actions(forPrompt: promptId)
        XCTAssertEqual(all.map(\.kind), [.created, .removed, .removed, .read], "in order, reads included")
        XCTAssertEqual(try store.actions(forPrompt: 9999).count, 0)
        XCTAssertEqual(try store.agents(), ["claude-code"])
    }

    func testOnlyUsefulLinesAreKeptAsRawWithTheirHash() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))
        let (count, hash) = try store.db.read { db in
            (try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM raw_lines")!,
             try String.fetchOne(db, sql: "SELECT sha256 FROM raw_lines ORDER BY id LIMIT 1")!)
        }
        XCTAssertEqual(count, 8, "the bookkeeping line is not kept")
        XCTAssertEqual(hash.count, 64)
        XCTAssertEqual(hash, Hash.sha256Hex(Data(sample[0].utf8)))
    }

    func testEveryRecordCarriesUserAndMachineIds() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))
        let n = try store.db.read { db in
            try Int.fetchOne(db, sql: """
                SELECT (SELECT COUNT(*) FROM actions WHERE user_id = ? AND machine_id = ?)
                     + (SELECT COUNT(*) FROM prompts WHERE user_id = ? AND machine_id = ?)
                     + (SELECT COUNT(*) FROM sessions WHERE user_id = ? AND machine_id = ?)
                     + (SELECT COUNT(*) FROM raw_lines WHERE user_id = ? AND machine_id = ?)
                """, arguments: [store.userId, store.machineId, store.userId, store.machineId,
                                 store.userId, store.machineId, store.userId, store.machineId])!
        }
        // 4 actions (a create, two removes, a failed read), 1 prompt, 1 session, 8 kept raw lines
        XCTAssertEqual(n, 4 + 1 + 1 + 8)
    }

    func testPositionIsRemembered() throws {
        let store = try Store(path: nil)
        XCTAssertEqual(try store.offset(of: "f1"), 0)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: 1234)
        XCTAssertEqual(try store.offset(of: "f1"), 1234)
    }

    func testSubagentPromptsAreNotPrompts() throws {
        let store = try Store(path: nil)
        let sub = #"{"type":"user","uuid":"x","sessionId":"s1","isSidechain":true,"message":{"role":"user","content":"do the subtask"}}"#
        try store.ingest(file: "f1", lines: lines([sub]), newOffset: 10)
        XCTAssertEqual(try store.prompts(since: day).count, 0)
    }

    func testACallWaitingForItsResultSurvivesARestart() throws {
        let dir = FileManager.default.currentDirectoryPath + "/.build/test-dbs"
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let path = dir + "/restart-\(UUID().uuidString).sqlite"
        defer { try? FileManager.default.removeItem(atPath: path) }

        let first = [prompt("remove old files", ts: "2026-12-21T09:00:00.000Z"),
                     call("t9", "Bash", input: #"{"command":"rm x"}"#, ts: "2026-12-21T09:00:01.000Z")]
        do {
            let s = try Store(path: path)
            try s.ingest(file: "f1", lines: lines(first), newOffset: size(first))
            XCTAssertEqual(try s.tiles(since: day)[.removed], nil)
        }   // "app quits" here, before the result is written

        let second = [result("t9", ts: "2026-12-21T09:00:02.000Z")]
        let s2 = try Store(path: path)
        try s2.ingest(file: "f1", lines: lines(second), newOffset: size(first) + size(second))
        XCTAssertEqual(try s2.tiles(since: day)[.removed], 1)
        XCTAssertEqual(try s2.prompts(since: day).first?.chips[.removed], 1, "the action still belongs to its prompt")
    }

    func testIdsStayTheSameAcrossOpens() throws {
        let dir = FileManager.default.currentDirectoryPath + "/.build/test-dbs"
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let path = dir + "/ids-\(UUID().uuidString).sqlite"
        defer { try? FileManager.default.removeItem(atPath: path) }
        let a = try Store(path: path)
        let b = try Store(path: path)
        XCTAssertEqual(a.userId, b.userId)
        XCTAssertEqual(a.machineId, b.machineId)
        XCTAssertNotEqual(a.userId, a.machineId)
    }

    func testUnknownTypesAreCountedAndTheirLinesKept() throws {
        let store = try Store(path: nil)
        let weird = [#"{"type":"brand-new-thing","x":1}"#, #"{"type":"brand-new-thing"}"#]
        try store.ingest(file: "f1", lines: lines(weird), newOffset: size(weird))
        XCTAssertEqual(try store.unknownTypes(), ["brand-new-thing": 2])
        let kept = try store.db.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM raw_lines")! }
        XCTAssertEqual(kept, 2)
    }

    func testSearchFindsPromptsAndWhatActionsTouched() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample + [
            prompt("sort the invoices by month", uuid: "u2", ts: "2026-12-21T10:00:00.000Z"),
        ]), newOffset: 9999)
        let byPrompt = try store.search("invoice")
        XCTAssertTrue(byPrompt.contains { $0.promptId != nil })
        let byFile = try store.search("old1.txt")
        XCTAssertTrue(byFile.contains { $0.actionId != nil })
        XCTAssertEqual(try store.search("   "), [])
        XCTAssertNoThrow(try store.search("a \"quoted\" (weird) AND* thing"))
    }

    func testSinceFiltersByTime() throws {
        let store = try Store(path: nil)
        try store.ingest(file: "f1", lines: lines(sample), newOffset: size(sample))
        let future = Date(timeIntervalSince1970: 4_000_000_000)
        XCTAssertEqual(try store.tiles(since: future), [:])
        XCTAssertEqual(try store.prompts(since: future).count, 0)
    }
}
