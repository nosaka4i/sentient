import XCTest
@testable import SentientCore

// Runs only when SENTIENT_SAMPLE_LOG points at a real Claude Code session file.
// Prints how many events of each kind the parser found, and fails if any line is malformed
// (apart from a half-written last line) so a format change is noticed.
final class RealLogTests: XCTestCase {
    func testRealSessionFile() throws {
        guard let path = ProcessInfo.processInfo.environment["SENTIENT_SAMPLE_LOG"] else {
            throw XCTSkip("set SENTIENT_SAMPLE_LOG to a session .jsonl to run this")
        }
        let handle = try FileHandle(forReadingFrom: URL(fileURLWithPath: path))
        defer { try? handle.close() }

        var counts: [String: Int] = [:]
        var unknownTypes: [String: Int] = [:]
        var tools: [String: Int] = [:]
        var malformed = 0
        var lines = 0
        var buffer = Data()

        var mapper = ActionMapper()
        var kinds: [String: Int] = [:]
        var unmapped: [String: Int] = [:]   // first word of commands we gave no plain verb
        func count(_ actions: [Action]) {
            for a in actions {
                kinds[a.kind.rawValue, default: 0] += 1
                if a.kind == .ranCommand, let first = a.detail?.split(whereSeparator: { $0 == " " || $0 == "\n" }).first {
                    unmapped[String(first), default: 0] += 1
                }
            }
        }

        func handleLine(_ line: Data) {
            if line.isEmpty { return }
            lines += 1
            for e in ClaudeCodeParser.parse(line: line) {
                count(mapper.feed(e))
                switch e {
                case .prompt: counts["prompt", default: 0] += 1
                case let .toolCall(c, _): counts["toolCall", default: 0] += 1; tools[c.name, default: 0] += 1
                case .toolResult: counts["toolResult", default: 0] += 1
                case .turnEnd: counts["turnEnd", default: 0] += 1
                case .sessionStart: counts["sessionStart", default: 0] += 1
                case .ignored: counts["ignored", default: 0] += 1
                case let .unknown(t): counts["unknown", default: 0] += 1; unknownTypes[t, default: 0] += 1
                case .malformed: malformed += 1
                }
            }
        }

        // Stream in 1 MB chunks and split on newlines, never loading the whole file.
        while true {
            let chunk = try handle.read(upToCount: 1 << 20) ?? Data()
            if chunk.isEmpty { break }
            buffer.append(chunk)
            while let nl = buffer.firstIndex(of: 10) {
                handleLine(buffer.subdata(in: buffer.startIndex..<nl))
                buffer.removeSubrange(buffer.startIndex...nl)
            }
        }
        handleLine(buffer)

        count(mapper.flush())
        print("actions: \(kinds.sorted { $0.value > $1.value })")
        print("commands with no plain verb, by first word: \(unmapped.sorted { $0.value > $1.value }.prefix(15))")
        print("lines: \(lines)  events: \(counts.sorted { $0.key < $1.key })  malformed: \(malformed)")
        print("tools: \(tools.sorted { $0.value > $1.value })")
        print("unknown types: \(unknownTypes)")
        XCTAssertLessThanOrEqual(malformed, 1, "more than a half-written last line failed to parse")
    }
}
