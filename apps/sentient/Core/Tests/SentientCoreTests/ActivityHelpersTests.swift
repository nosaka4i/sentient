import XCTest
@testable import SentientCore

final class ActivityHelpersTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    func testPeriodStarts() {
        XCTAssertEqual(Period.lastHour.start(now: now, lastLooked: nil), now.addingTimeInterval(-3600))
        XCTAssertEqual(Period.last24Hours.start(now: now, lastLooked: nil), now.addingTimeInterval(-86_400))
        XCTAssertEqual(Period.last7Days.start(now: now, lastLooked: nil), now.addingTimeInterval(-7 * 86_400))
        XCTAssertEqual(Period.last30Days.start(now: now, lastLooked: nil), now.addingTimeInterval(-30 * 86_400))
        XCTAssertNil(Period.allTime.start(now: now, lastLooked: nil))
        let seen = now.addingTimeInterval(-500)
        XCTAssertEqual(Period.sinceLastLooked.start(now: now, lastLooked: seen), seen)
        XCTAssertNil(Period.sinceLastLooked.start(now: now, lastLooked: nil), "first launch: show everything")
        XCTAssertEqual(Period.allCases.count, 6)
        for p in Period.allCases { XCTAssertFalse(p.headlineSuffix.isEmpty) }
        XCTAssertEqual(Period.last24Hours.headlineSuffix, "today")
    }

    func testAgentNames() {
        XCTAssertEqual(AgentInfo.name("claude-code"), "Claude Code")
        XCTAssertEqual(AgentInfo.name("claude-desktop"), "Claude Desktop")
        XCTAssertEqual(AgentInfo.name("codex"), "Codex")
        XCTAssertEqual(AgentInfo.name("other"), "other")
        XCTAssertTrue(AgentInfo.isCommandLine("claude-code"))
        XCTAssertFalse(AgentInfo.isCommandLine("claude-desktop"))
    }

    func testDurationWording() {
        XCTAssertEqual(Activity.duration(ms: 0), "0 s")
        XCTAssertEqual(Activity.duration(ms: 45_000), "45 s")
        XCTAssertEqual(Activity.duration(ms: 682_000), "11 min")
        XCTAssertEqual(Activity.duration(ms: 4_200_000), "1 h 10 min")
        XCTAssertEqual(Activity.duration(ms: 3_600_000), "1 h")
        XCTAssertEqual(Activity.duration(ms: -5), "0 s")
    }

    private func feedRow(_ id: Int64, agent: String, at seconds: Double?) -> FeedRow {
        FeedRow(id: id, kind: .created, subject: "/a/\(id)", connector: nil, detail: nil, failed: false,
                timestamp: seconds.map { Date(timeIntervalSince1970: $0) }, agent: agent, project: nil, sessionId: "s", promptId: nil, promptText: nil)
    }

    func testGroupByAgentPutsTheMostRecentAgentFirstAndKeepsRowOrder() {
        let rows = [feedRow(1, agent: "codex", at: 50), feedRow(2, agent: "claude-code", at: 90), feedRow(3, agent: "codex", at: 40),
                    feedRow(4, agent: "claude-code", at: 10), feedRow(5, agent: "none", at: nil)]
        let g = Activity.groupByAgent(rows)
        XCTAssertEqual(g.map(\.agent), ["claude-code", "codex", "none"])
        XCTAssertEqual(g[0].rows.map(\.id), [2, 4])
        XCTAssertEqual(g[1].rows.map(\.id), [1, 3])
        XCTAssertTrue(Activity.groupByAgent([]).isEmpty)
    }

    func testKindSymbolsMatchWhatFeedRowsShow() {
        for kind in ActionKind.allCases {
            let row = FeedRow(id: 1, kind: kind, subject: "/a/b", connector: nil, detail: nil, failed: false,
                              timestamp: nil, agent: "claude-code", project: nil, sessionId: "s", promptId: nil, promptText: nil)
            XCTAssertEqual(kind.symbol, row.text.symbol, "\(kind)")
        }
    }

    func testBuckets() {
        let from = now, to = now.addingTimeInterval(100)
        let dates = [0.0, 5, 45, 99, 100, 150, -3].map { now.addingTimeInterval($0) }
        XCTAssertEqual(Activity.buckets(dates, from: from, to: to, count: 4), [2, 1, 0, 2], "100 s lands in the last slice; outside the range is ignored")
        XCTAssertEqual(Activity.buckets(dates, from: from, to: from, count: 3), [0, 0, 1], "zero-length range")
        XCTAssertEqual(Activity.buckets([], from: from, to: to, count: 2), [0, 0])
        XCTAssertEqual(Activity.buckets(dates, from: from, to: to, count: 0), [])
    }
}
