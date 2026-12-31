import XCTest
@testable import SentientCore

final class AlertsStoreTests: XCTestCase {
    private let rules = AlertRules(home: "/Users/hu")

    private func prompt(session: String, ts: String) -> String {
        #"{"type":"user","uuid":"u-\#(session)","sessionId":"\#(session)","cwd":"/work/invoices","timestamp":"\#(ts)","isSidechain":false,"message":{"role":"user","content":"tidy up"}}"#
    }
    private func call(_ id: String, _ name: String, input: String, session: String, ts: String) -> String {
        #"{"type":"assistant","uuid":"a-\#(id)","sessionId":"\#(session)","cwd":"/work/invoices","timestamp":"\#(ts)","message":{"role":"assistant","content":[{"type":"tool_use","id":"\#(id)","name":"\#(name)","input":\#(input)}]}}"#
    }
    private func result(_ id: String, session: String, ts: String) -> String {
        #"{"type":"user","uuid":"r-\#(id)","sessionId":"\#(session)","timestamp":"\#(ts)","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"\#(id)","content":"x","is_error":false}]}}"#
    }

    private func store(_ strings: [String]) throws -> Store {
        let store = try Store(path: nil)
        var offset = 0
        let lines = strings.map { s -> Store.LogLine in
            defer { offset += s.utf8.count + 1 }
            return Store.LogLine(offset: offset, data: Data(s.utf8))
        }
        try store.ingest(file: "f1", lines: lines, newOffset: offset)
        return store
    }

    private var sample: [String] {
        [
            prompt(session: "s1", ts: "2026-12-21T09:00:00.000Z"),
            call("t1", "Read", input: #"{"file_path":"/Users/hu/.ssh/config"}"#, session: "s1", ts: "2026-12-21T09:00:01.000Z"),
            result("t1", session: "s1", ts: "2026-12-21T09:00:02.000Z"),
            call("t2", "Read", input: #"{"file_path":"/Users/hu/.ssh/config"}"#, session: "s1", ts: "2026-12-21T09:00:03.000Z"),
            result("t2", session: "s1", ts: "2026-12-21T09:00:04.000Z"),
            call("t3", "Write", input: #"{"file_path":"/Users/hu/Documents/x.txt","content":"x"}"#, session: "s1", ts: "2026-12-21T09:00:05.000Z"),
            result("t3", session: "s1", ts: "2026-12-21T09:00:06.000Z"),
            call("t4", "Write", input: #"{"file_path":"/work/invoices/a.txt","content":"x"}"#, session: "s1", ts: "2026-12-21T09:00:07.000Z"),
            result("t4", session: "s1", ts: "2026-12-21T09:00:08.000Z"),
        ]
    }

    func testRepeatsOfTheSameAccessAreOneAlertWithACount() throws {
        let alerts = try store(sample).alerts(rules: rules)
        XCTAssertEqual(alerts.count, 2, "the ssh read (twice) and the write outside; the write inside the folder is fine")
        let ssh = try XCTUnwrap(alerts.first { $0.reason == .credentials })
        XCTAssertEqual(ssh.path, "/Users/hu/.ssh/config")
        XCTAssertEqual(ssh.count, 2)
        XCTAssertEqual(ssh.action.promptText, "tidy up")
        XCTAssertEqual(alerts.first { $0.reason == .outsideProject }?.path, "/Users/hu/Documents/x.txt")
    }

    func testAcknowledgingClearsOnlyThatAlert() throws {
        let store = try store(sample)
        let ssh = try XCTUnwrap(store.alerts(rules: rules).first { $0.reason == .credentials })
        try store.acknowledge(ssh.id)
        let left = try store.alerts(rules: rules)
        XCTAssertEqual(left.map(\.reason), [.outsideProject])
        try store.acknowledge(ssh.id)   // twice is harmless
        XCTAssertEqual(try store.alerts(rules: rules).count, 1)
    }

    func testActionCountsTotalEveryKindInThePeriod() throws {
        let store = try store(sample)
        let all = try store.actionCounts(since: nil)
        XCTAssertEqual(all.kinds[.read], 2)
        XCTAssertEqual((all.kinds[.created] ?? 0) + (all.kinds[.updated] ?? 0), 2, "the two writes, whichever way they are classed")
        XCTAssertEqual(all.failed, 0)
        XCTAssertEqual(try store.actionCounts(since: nil, agent: "claude-code"), all)
        XCTAssertEqual(try store.actionCounts(since: nil, agent: "codex"), ActionCounts())
        XCTAssertEqual(try store.actionCounts(since: nil, sessionId: "s1"), all)
        XCTAssertEqual(try store.actionCounts(since: nil, sessionId: "other"), ActionCounts())
        XCTAssertEqual(try store.actionCounts(since: Date(timeIntervalSince1970: 4_000_000_000)), ActionCounts())
    }

    func testCountsPerAgentAndFilter() throws {
        let store = try store(sample)
        XCTAssertEqual(try store.alertCounts(rules: rules), ["claude-code": 2])
        XCTAssertEqual(try store.alerts(agent: "claude-code", rules: rules).count, 2)
        XCTAssertEqual(try store.alerts(agent: "codex", rules: rules).count, 0)
    }

    func testTheSameAccessInAnotherSessionIsAnotherAlert() throws {
        let more = sample + [
            prompt(session: "s2", ts: "2026-12-22T09:00:00.000Z"),
            call("t9", "Read", input: #"{"file_path":"/Users/hu/.ssh/config"}"#, session: "s2", ts: "2026-12-22T09:00:01.000Z"),
            result("t9", session: "s2", ts: "2026-12-22T09:00:02.000Z"),
        ]
        let store = try store(more)
        let ssh = try store.alerts(rules: rules).filter { $0.reason == .credentials }
        XCTAssertEqual(ssh.count, 2)
        XCTAssertEqual(ssh.first?.action.sessionId, "s2", "newest first")
    }
}

final class AlertTextTests: XCTestCase {
    private func alert(_ reason: AlertReason, _ kind: ActionKind, _ path: String) -> AlertRow {
        let row = FeedRow(id: 1, kind: kind, subject: path, connector: nil, detail: nil, failed: false, timestamp: nil,
                          agent: "claude-code", project: nil, sessionId: "s", promptId: nil, promptText: nil)
        return AlertRow(id: "k", reason: reason, path: path, count: 1, action: row)
    }

    func testTitlesAreShortAndPlain() {
        XCTAssertEqual(AlertText.title(alert(.credentials, .read, "/Users/hu/.ssh/config")), "Read your SSH settings and keys")
        XCTAssertEqual(AlertText.title(alert(.startupFile, .updated, "/Users/hu/.zshrc")), "Changed your shell startup file (.zshrc)")
        XCTAssertEqual(AlertText.title(alert(.systemFolder, .read, "/etc/hosts")), "Read a system file (hosts)")
        XCTAssertEqual(AlertText.title(alert(.credentials, .read, "/work/x/.env")), "Read an .env file")
        XCTAssertEqual(AlertText.title(alert(.outsideProject, .removed, "/Users/hu/Documents/old-notes.txt")),
                       "Removed old-notes.txt outside the project")
    }

    func testExplanationsDescribeThePlaceNotTheAgent() {
        let about = AlertText.about(alert(.credentials, .read, "/Users/hu/.aws/credentials"))
        XCTAssertEqual(about, "Your Amazon Web Services login details.")
        XCTAssertEqual(AlertText.about(alert(.outsideProject, .updated, "/Users/hu/Documents/x.txt")),
                       "This is outside the folder the agent was started in.")
    }
}
