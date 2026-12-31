import Foundation

/// Reads the new, complete lines of an append-only log file, in a stream: never the whole file at once.
public enum LogReader {
    public struct Batch {
        public var lines: [Store.LogLine]
        /// Where to continue next time: just after the last complete line returned.
        public var newOffset: Int
        public var reachedEnd: Bool
    }

    /// Reads from `offset` up to about `maxBytes` of whole lines. A half-written last line is left for next time.
    /// If the file is now shorter than `offset` it was replaced or truncated, so reading starts again from 0.
    public static func readNew(file: URL, from offset: Int, maxBytes: Int = 8 << 20) throws -> Batch {
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        let size = Int(try handle.seekToEnd())
        var position = offset > size ? 0 : offset
        try handle.seek(toOffset: UInt64(position))

        var lines: [Store.LogLine] = []
        var carry = Data()        // bytes of an unfinished line from the previous chunk
        var batchBytes = 0

        while true {
            let chunk = try handle.read(upToCount: 1 << 20) ?? Data()
            if chunk.isEmpty { return Batch(lines: lines, newOffset: position, reachedEnd: true) }
            var buffer = carry
            buffer.append(chunk)
            var lineStart = buffer.startIndex
            while let nl = buffer[lineStart...].firstIndex(of: 10) {
                let lineData = buffer.subdata(in: lineStart..<nl)
                lines.append(Store.LogLine(offset: position, data: lineData))
                let consumed = nl - lineStart + 1
                position += consumed
                batchBytes += consumed
                lineStart = nl + 1
            }
            carry = buffer.subdata(in: lineStart..<buffer.endIndex)
            if batchBytes >= maxBytes { return Batch(lines: lines, newOffset: position, reachedEnd: false) }
        }
    }

    /// Every session log under a Claude Code folder (`~/.claude`): `projects/**/*.jsonl`, subagent logs included.
    public static func sessionFiles(under claudeRoot: URL) -> [URL] {
        let projects = claudeRoot.appendingPathComponent("projects")
        guard let en = FileManager.default.enumerator(at: projects, includingPropertiesForKeys: nil, options: [.skipsHiddenFiles]) else { return [] }
        var out: [URL] = []
        for case let u as URL in en where u.pathExtension == "jsonl" { out.append(u) }
        return out.sorted { $0.path < $1.path }
    }
}

extension LogReader {
    /// Every session log under a Codex folder (`~/.codex`): `sessions/YYYY/MM/DD/rollout-*.jsonl`.
    public static func codexSessionFiles(under codexRoot: URL) -> [URL] {
        let sessions = codexRoot.appendingPathComponent("sessions")
        guard let en = FileManager.default.enumerator(at: sessions, includingPropertiesForKeys: nil, options: [.skipsHiddenFiles]) else { return [] }
        var out: [URL] = []
        for case let u as URL in en where u.pathExtension == "jsonl" && u.lastPathComponent.hasPrefix("rollout-") { out.append(u) }
        return out.sorted { $0.path < $1.path }
    }

    /// The first line of a file, or nil when it is empty or its first line is not finished yet.
    static func firstLine(of file: URL) -> Data? {
        guard let batch = try? readNew(file: file, from: 0, maxBytes: 1), let first = batch.lines.first else { return nil }
        return first.data
    }
}

public struct SyncStats: Equatable {
    public var files = 0
    public var lines = 0
    public var bytes = 0
}

public enum LogSync {
    /// Brings the store up to date with every session log under `claudeRoot`. Safe to call again and again:
    /// each file continues from where it stopped, so only appended lines are read.
    @discardableResult
    public static func sync(claudeRoot: URL, store: Store, batchBytes: Int = 8 << 20) throws -> SyncStats {
        var stats = SyncStats()
        for file in LogReader.sessionFiles(under: claudeRoot) {
            try sync(file: file, agent: "claude-code", store: store, batchBytes: batchBytes, stats: &stats)
        }
        return stats
    }

    /// The same for a Codex folder (`~/.codex`). A subagent's log is skipped: it replays its parent's history.
    @discardableResult
    public static func sync(codexRoot: URL, store: Store, batchBytes: Int = 8 << 20) throws -> SyncStats {
        var stats = SyncStats()
        for file in LogReader.codexSessionFiles(under: codexRoot) {
            // Only a file we have not read yet needs the check; one we have read was not a subagent's.
            if try store.offset(of: file.path) == 0 {
                guard let first = LogReader.firstLine(of: file) else { continue }   // empty or half-written: try next time
                if CodexParser.isSubagentLog(firstLine: first) { continue }
            }
            try sync(file: file, agent: CodexParser.agentName, store: store, batchBytes: batchBytes, stats: &stats)
        }
        return stats
    }

    private static func sync(file: URL, agent: String, store: Store, batchBytes: Int, stats: inout SyncStats) throws {
        let key = file.path
        var offset = try store.offset(of: key)
        let size = (try? file.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
        if offset == size { return }
        var touched = false
        while true {
            let batch = try LogReader.readNew(file: file, from: offset, maxBytes: batchBytes)
            if batch.lines.isEmpty && batch.newOffset == offset { break }
            try store.ingest(file: key, agent: agent, lines: batch.lines, newOffset: batch.newOffset)
            stats.lines += batch.lines.count
            stats.bytes += batch.newOffset - offset
            offset = batch.newOffset
            touched = true
            if batch.reachedEnd { break }
        }
        if touched { stats.files += 1 }
    }
}
