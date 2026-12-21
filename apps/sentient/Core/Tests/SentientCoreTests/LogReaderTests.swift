import XCTest
@testable import SentientCore

final class LogReaderTests: XCTestCase {
    private var dir: URL!

    override func setUpWithError() throws {
        dir = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
            .appendingPathComponent(".build/test-logs/\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir.appendingPathComponent("projects/-work-app"), withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: dir)
    }

    private func file(_ name: String = "s1.jsonl") -> URL { dir.appendingPathComponent("projects/-work-app/\(name)") }

    private func append(_ text: String, to url: URL) throws {
        if let h = try? FileHandle(forWritingTo: url) {
            defer { try? h.close() }
            try h.seekToEnd()
            try h.write(contentsOf: Data(text.utf8))
        } else {
            try Data(text.utf8).write(to: url)
        }
    }

    func testReadsWholeLinesWithTheirOffsets() throws {
        try append("aaa\nbb\nc\n", to: file())
        let b = try LogReader.readNew(file: file(), from: 0)
        XCTAssertEqual(b.lines.map { String(decoding: $0.data, as: UTF8.self) }, ["aaa", "bb", "c"])
        XCTAssertEqual(b.lines.map(\.offset), [0, 4, 7])
        XCTAssertEqual(b.newOffset, 9)
        XCTAssertTrue(b.reachedEnd)
    }

    func testAHalfWrittenLastLineIsLeftForNextTime() throws {
        try append("one\ntwo\nthr", to: file())
        let b1 = try LogReader.readNew(file: file(), from: 0)
        XCTAssertEqual(b1.lines.count, 2)
        XCTAssertEqual(b1.newOffset, 8)
        try append("ee\n", to: file())
        let b2 = try LogReader.readNew(file: file(), from: b1.newOffset)
        XCTAssertEqual(b2.lines.map { String(decoding: $0.data, as: UTF8.self) }, ["three"])
    }

    func testOnlyAppendedLinesAreReadOnTheNextPass() throws {
        try append("a\nb\n", to: file())
        let b1 = try LogReader.readNew(file: file(), from: 0)
        try append("c\n", to: file())
        let b2 = try LogReader.readNew(file: file(), from: b1.newOffset)
        XCTAssertEqual(b2.lines.map { String(decoding: $0.data, as: UTF8.self) }, ["c"])
    }

    func testAShorterFileIsReadAgainFromTheStart() throws {
        try append("a long first line\n", to: file())
        let b1 = try LogReader.readNew(file: file(), from: 0)
        try Data("x\n".utf8).write(to: file())          // replaced by something shorter
        let b2 = try LogReader.readNew(file: file(), from: b1.newOffset)
        XCTAssertEqual(b2.lines.map { String(decoding: $0.data, as: UTF8.self) }, ["x"])
    }

    func testBigFilesComeInBatchesWithoutLosingLines() throws {
        let text = (0..<30000).map { "line-\($0)-" + String(repeating: "x", count: 100) }.joined(separator: "\n") + "\n"
        try append(text, to: file())
        var offset = 0
        var total = 0
        var batches = 0
        while true {
            let b = try LogReader.readNew(file: file(), from: offset, maxBytes: 100_000)
            total += b.lines.count
            offset = b.newOffset
            batches += 1
            if b.reachedEnd { break }
        }
        XCTAssertEqual(total, 30000)
        XCTAssertGreaterThan(batches, 2)
    }

    func testSessionFilesIncludeSubagentLogs() throws {
        try append("{}\n", to: file())
        let sub = dir.appendingPathComponent("projects/-work-app/s1/subagents")
        try FileManager.default.createDirectory(at: sub, withIntermediateDirectories: true)
        try append("{}\n", to: sub.appendingPathComponent("agent-1.jsonl"))
        try append("x", to: dir.appendingPathComponent("projects/-work-app/notes.txt"))
        let names = LogReader.sessionFiles(under: dir).map(\.lastPathComponent)
        XCTAssertEqual(names.sorted(), ["agent-1.jsonl", "s1.jsonl"])
    }

    func testSyncReadsOnlyWhatIsNewEachTime() throws {
        let store = try Store(path: nil)
        let p = #"{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/work/app","timestamp":"2026-12-21T09:00:00.000Z","message":{"role":"user","content":"hello"}}"#
        try append(p + "\n", to: file())
        var stats = try LogSync.sync(claudeRoot: dir, store: store)
        XCTAssertEqual(stats.lines, 1)
        XCTAssertEqual(stats.files, 1)

        stats = try LogSync.sync(claudeRoot: dir, store: store)
        XCTAssertEqual(stats, SyncStats(), "nothing new, nothing read")

        try append(p.replacingOccurrences(of: "u1", with: "u2") + "\n", to: file())
        stats = try LogSync.sync(claudeRoot: dir, store: store)
        XCTAssertEqual(stats.lines, 1)
        XCTAssertEqual(try store.prompts(since: Date(timeIntervalSince1970: 0)).count, 2)
    }
}
