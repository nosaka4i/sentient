import XCTest
@testable import SentientCore

final class CodexSyncTests: XCTestCase {
    private let main = "01a1bdd6-8841-70c3-8f7b-501198dc59a4"
    private let sub = "01a1be16-f4ac-7053-94f4-d6745d85e506"
    private var root: URL!

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("codex-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: root)
    }

    private func write(_ id: String, _ lines: [String], day: String = "2026/11/09") throws -> URL {
        let dir = root.appendingPathComponent("sessions/\(day)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("rollout-2026-11-09T01-05-15-\(id).jsonl")
        try (lines.joined(separator: "\n") + "\n").write(to: file, atomically: true, encoding: .utf8)
        return file
    }

    private func item(_ item: String, ts: String) -> String {
        #"{"timestamp":"\#(ts)","type":"event_msg","payload":{"type":"item_completed","item":\#(item)}}"#
    }

    private var mainSession: [String] {
        [
            #"{"timestamp":"2026-11-09T01:05:15.000Z","type":"session_meta","payload":{"id":"\#(main)","cwd":"/work/invoices","thread_source":"user","source":"exec"}}"#,
            item(#"{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"look around"}]}"#, ts: "2026-11-09T01:05:20.000Z"),
            item(#"{"type":"CommandExecution","id":"c1","command":["/bin/bash","-lc","cat ~/.ssh/config"],"cwd":"file:///work/invoices","status":"completed","aggregated_output":"","exit_code":0}"#, ts: "2026-11-09T01:05:21.000Z"),
            item(#"{"type":"FileChange","id":"f1","status":"completed","stderr":"","changes":{"/Users/hu/Documents/x.txt":{"type":"add","content":"x"}}}"#, ts: "2026-11-09T01:05:22.000Z"),
            item(#"{"type":"Extension","kind":"web.search","id":"w1","query":"swift","action":{}}"#, ts: "2026-11-09T01:05:23.000Z"),
            #"{"timestamp":"2026-11-09T01:05:30.000Z","type":"event_msg","payload":{"type":"task_complete","duration_ms":9000}}"#,
        ]
    }

    private var subSession: [String] {
        [
            // As in real files: the subagent's own header first, then its parent's, replayed.
            #"{"timestamp":"2026-11-09T01:06:00.000Z","type":"session_meta","payload":{"id":"\#(sub)","cwd":"/work/invoices","thread_source":"subagent","source":{"subagent":{"thread_spawn":{"parent_thread_id":"\#(main)"}}}}}"#,
            #"{"timestamp":"2026-11-09T01:06:00.001Z","type":"session_meta","payload":{"id":"\#(main)","cwd":"/work/invoices","thread_source":"user","source":"exec"}}"#,
            item(#"{"type":"UserMessage","id":"replayed","content":[{"type":"text","text":"look around"}]}"#, ts: "2026-11-09T01:06:00.002Z"),
        ]
    }

    func testSyncReadsASessionIntoPromptsActionsAndAnAgentNamedCodex() throws {
        _ = try write(main, mainSession)
        let store = try Store(path: nil)
        let stats = try LogSync.sync(codexRoot: root, store: store)
        XCTAssertEqual(stats.files, 1)

        let prompts = try store.prompts(since: nil, agent: "codex")
        XCTAssertEqual(prompts.map(\.text), ["look around"])
        XCTAssertEqual(prompts.first?.project, "invoices", "the folder the session started in")
        XCTAssertEqual(prompts.first?.durationMs, 9000)

        let kinds = try store.feed(since: nil, agent: "codex", includeReads: true).map(\.kind)
        XCTAssertEqual(Set(kinds), [.read, .created, .network])

        // The alert rules apply to Codex the same way: the ssh read and the write outside the folder.
        let alerts = try store.alerts(rules: AlertRules(home: "/Users/hu"))
        XCTAssertEqual(Set(alerts.map(\.reason)), [.credentials, .outsideProject])
        XCTAssertEqual(try store.alertCounts(rules: AlertRules(home: "/Users/hu")), ["codex": 2])
    }

    func testSyncingAgainReadsNothingNewAndAppendedLinesAreSeen() throws {
        let file = try write(main, mainSession)
        let store = try Store(path: nil)
        try LogSync.sync(codexRoot: root, store: store)
        XCTAssertEqual(try LogSync.sync(codexRoot: root, store: store).files, 0)

        let more = item(#"{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"and again"}]}"#, ts: "2026-11-09T02:00:00.000Z") + "\n"
        let handle = try FileHandle(forWritingTo: file)
        try handle.seekToEnd()
        try handle.write(contentsOf: Data(more.utf8))
        try handle.close()
        XCTAssertEqual(try LogSync.sync(codexRoot: root, store: store).files, 1)
        XCTAssertEqual(try store.prompts(since: nil, agent: "codex").count, 2)
    }

    func testSubagentLogsAreSkippedSoNothingIsCountedTwice() throws {
        _ = try write(main, mainSession)
        _ = try write(sub, subSession)
        let store = try Store(path: nil)
        let stats = try LogSync.sync(codexRoot: root, store: store)
        XCTAssertEqual(stats.files, 1)
        XCTAssertEqual(try store.sessions(since: nil, agent: "codex").count, 1)
    }

    func testStatusCountsSessionsAndUnrecognisedRecordsPerAgent() throws {
        var lines = mainSession
        lines.append(#"{"timestamp":"2026-11-09T01:07:00.000Z","type":"brand_new_record","payload":{}}"#)
        _ = try write(main, lines)
        let store = try Store(path: nil)
        try LogSync.sync(codexRoot: root, store: store)
        let codex = try store.agentStatus(agent: "codex")
        XCTAssertEqual(codex.sessions, 1)
        XCTAssertEqual(codex.unrecognised, 1)
        XCTAssertNotNil(codex.lastActivity, "a session with prompts and actions has a last activity time")
        XCTAssertEqual(try store.agentStatus(agent: "claude-code"), AgentStatus(sessions: 0, unrecognised: 0))
        XCTAssertNil(try store.agentStatus(agent: "claude-code").lastActivity, "nothing saved, no last activity")
    }

    func testDeletingOneAgentsDataLeavesTheOtherAlone() throws {
        _ = try write(main, mainSession)
        let store = try Store(path: nil)
        try LogSync.sync(codexRoot: root, store: store)
        let claude = [
            #"{"type":"user","uuid":"u1","sessionId":"c1","cwd":"/work/x","timestamp":"2026-12-21T09:00:00.000Z","isSidechain":false,"message":{"role":"user","content":"hello"}}"#,
            #"{"type":"assistant","uuid":"a1","sessionId":"c1","cwd":"/work/x","timestamp":"2026-12-21T09:00:01.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/work/x/a.txt"}}]}}"#,
        ]
        var offset = 0
        let lines = claude.map { s -> Store.LogLine in
            defer { offset += s.utf8.count + 1 }
            return Store.LogLine(offset: offset, data: Data(s.utf8))
        }
        try store.ingest(file: "claude-file", lines: lines, newOffset: offset)
        XCTAssertEqual(try store.agentStatus(agent: "claude-code").sessions, 1)

        try store.deleteData(agent: "codex")

        XCTAssertEqual(try store.agentStatus(agent: "codex"), AgentStatus(sessions: 0, unrecognised: 0))
        XCTAssertTrue(try store.prompts(since: nil, agent: "codex").isEmpty)
        XCTAssertTrue(try store.feed(since: nil, agent: "codex", includeReads: true).isEmpty)
        XCTAssertEqual(try store.prompts(since: nil, agent: "claude-code").map(\.text), ["hello"], "the other agent is untouched")
        XCTAssertEqual(try store.agents(), ["claude-code"])

        // Allowed again later: its logs are read from the start, so the history comes back.
        XCTAssertEqual(try LogSync.sync(codexRoot: root, store: store).files, 1)
        XCTAssertEqual(try store.prompts(since: nil, agent: "codex").map(\.text), ["look around"])
    }

    func testReadingTheSameLinesAgainAddsNothing() throws {
        let store = try Store(path: nil)
        let claude = [
            #"{"type":"user","uuid":"u1","sessionId":"c1","cwd":"/work/x","timestamp":"2026-12-21T09:00:00.000Z","isSidechain":false,"message":{"role":"user","content":"hello"}}"#,
            #"{"type":"assistant","uuid":"a1","sessionId":"c1","cwd":"/work/x","timestamp":"2026-12-21T09:00:01.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/work/x/a.txt"}}]}}"#,
            #"{"type":"user","uuid":"r1","sessionId":"c1","timestamp":"2026-12-21T09:00:02.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x","is_error":false}]}}"#,
        ]
        var offset = 0
        let lines = claude.map { s -> Store.LogLine in
            defer { offset += s.utf8.count + 1 }
            return Store.LogLine(offset: offset, data: Data(s.utf8))
        }
        try store.ingest(file: "f1", lines: lines, newOffset: offset)
        try store.ingest(file: "f1", lines: lines, newOffset: offset)          // the cursor was lost: the same file from byte 0
        try store.ingest(file: "moved/f1", lines: lines, newOffset: offset)    // or the same log under another path

        XCTAssertEqual(try store.prompts(since: nil, agent: "claude-code").count, 1)
        XCTAssertEqual(try store.feed(since: nil, agent: "claude-code", includeReads: true).count, 1)
    }

    func testUnrecognisedRecordsAreCountedPerAgentEvenForTheSameType() throws {
        _ = try write(main, mainSession + [#"{"timestamp":"2026-11-09T01:07:00.000Z","type":"brand_new_record","payload":{}}"#])
        let store = try Store(path: nil)
        try LogSync.sync(codexRoot: root, store: store)
        let odd = #"{"type":"brand_new_record","sessionId":"c1"}"#
        try store.ingest(file: "cf", lines: [Store.LogLine(offset: 0, data: Data(odd.utf8))], newOffset: odd.utf8.count + 1)
        XCTAssertEqual(try store.agentStatus(agent: "codex").unrecognised, 1)
        XCTAssertEqual(try store.agentStatus(agent: "claude-code").unrecognised, 1)
    }

    func testNoCodexFolderIsNotAnError() throws {
        let store = try Store(path: nil)
        XCTAssertEqual(try LogSync.sync(codexRoot: root, store: store), SyncStats())
    }

    /// Optional: reads real Codex sessions (set SENTIENT_CODEX_ROOT to a `~/.codex` folder) and prints what came out.
    func testRealCodexSessionsIfProvided() throws {
        guard let path = ProcessInfo.processInfo.environment["SENTIENT_CODEX_ROOT"] else { throw XCTSkip("set SENTIENT_CODEX_ROOT") }
        let store = try Store(path: nil)
        let stats = try LogSync.sync(codexRoot: URL(fileURLWithPath: path), store: store)
        let counts = try store.actionCounts(since: nil)
        let unknown = try store.unknownTypes()
        print("CODEX REAL: files \(stats.files), lines \(stats.lines), prompts \(try store.prompts(since: nil).count), sessions \(try store.sessions(since: nil).count)")
        print("CODEX REAL: actions \(counts.kinds.map { "\($0.key.rawValue)=\($0.value)" }.sorted()), failed \(counts.failed)")
        print("CODEX REAL: unknown types \(unknown)")
        XCTAssertGreaterThan(stats.files, 0)
    }
}
