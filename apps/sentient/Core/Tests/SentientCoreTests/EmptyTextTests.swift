import XCTest
@testable import SentientCore

final class EmptyTextTests: XCTestCase {
    func testNothingSavedSaysSentientHasNotFoundAnySessions() {
        let text = EmptyText.message(agentName: "Codex", savedSessions: 0, noun: "prompts")
        XCTAssertTrue(text.contains("hasn't found any Codex sessions yet"))
        XCTAssertTrue(text.contains("Once there's Codex usage, its activity will start to appear here."))
        XCTAssertFalse(text.contains("Use Codex"))
        XCTAssertFalse(text.contains("time range"))
    }

    func testSavedSessionsButNothingInTheRangeSaysTryALongerRange() {
        XCTAssertEqual(EmptyText.message(agentName: "Claude Code", savedSessions: 4, noun: "activity"),
                       "No activity in this time range. You may try adjusting to a different range.")
        XCTAssertEqual(EmptyText.message(agentName: "Claude Code", savedSessions: 1, noun: "sessions"),
                       "No sessions in this time range. You may try adjusting to a different range.")
    }

    func testTheNounIsIgnoredWhenNothingWasFound() {
        let a = EmptyText.message(agentName: "Codex", savedSessions: 0, noun: "prompts")
        let b = EmptyText.message(agentName: "Codex", savedSessions: 0, noun: "sessions")
        XCTAssertEqual(a, b)
    }
}
