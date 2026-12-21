import Foundation
import GRDB

// What the screens ask for: tile counts, prompt cards, sessions, search.

public struct PromptCard: Equatable {
    public var id: Int64
    public var text: String
    public var timestamp: Date?
    public var durationMs: Int?
    public var sessionId: String
    public var project: String?
    /// What the prompt caused: count per kind (failed actions are not counted).
    public var chips: [ActionKind: Int]
    /// How many actions failed.
    public var failedCount: Int
}

public struct SessionRow: Equatable {
    public var id: String
    public var agent: String
    public var project: String?
    public var startedAt: Date?
    public var endedAt: Date?
    public var promptCount: Int
    public var chips: [ActionKind: Int]
}

public struct SearchHit: Equatable {
    public var promptId: Int64?
    public var actionId: Int64?
    public var snippet: String
}

extension Store {
    /// Counts per kind of action since a time. Failed actions are not counted.
    public func tiles(since: Date) throws -> [ActionKind: Int] {
        try db.read { db in
            var out: [ActionKind: Int] = [:]
            let rows = try Row.fetchAll(db, sql: """
                SELECT kind, COUNT(*) AS n FROM actions WHERE ts >= ? AND failed = 0 GROUP BY kind
                """, arguments: [since.timeIntervalSince1970])
            for r in rows { if let k = ActionKind(rawValue: r["kind"]) { out[k] = r["n"] } }
            return out
        }
    }

    /// Prompts since a time, newest first, each with what it caused.
    public func prompts(since: Date, limit: Int = 200) throws -> [PromptCard] {
        try db.read { db in
            let rows = try Row.fetchAll(db, sql: """
                SELECT p.id, p.text, p.ts, p.duration_ms, p.session_id, s.project
                FROM prompts p LEFT JOIN sessions s ON s.id = p.session_id
                WHERE p.ts >= ? ORDER BY p.ts DESC, p.id DESC LIMIT ?
                """, arguments: [since.timeIntervalSince1970, limit])
            return try rows.map { r in
                let id: Int64 = r["id"]
                var chips: [ActionKind: Int] = [:]
                var failed = 0
                for c in try Row.fetchAll(db, sql: "SELECT kind, failed, COUNT(*) AS n FROM actions WHERE prompt_id = ? GROUP BY kind, failed", arguments: [id]) {
                    let n: Int = c["n"]
                    if (c["failed"] as Int) != 0 { failed += n } else if let k = ActionKind(rawValue: c["kind"]) { chips[k, default: 0] += n }
                }
                return PromptCard(id: id, text: r["text"], timestamp: (r["ts"] as Double?).map(Date.init(timeIntervalSince1970:)),
                                  durationMs: r["duration_ms"], sessionId: r["session_id"], project: r["project"],
                                  chips: chips, failedCount: failed)
            }
        }
    }

    /// Sessions that had activity since a time, newest first.
    public func sessions(since: Date, limit: Int = 200) throws -> [SessionRow] {
        try db.read { db in
            let rows = try Row.fetchAll(db, sql: """
                SELECT id, agent, project, started_at, ended_at,
                       (SELECT COUNT(*) FROM prompts WHERE session_id = sessions.id) AS prompts
                FROM sessions WHERE ended_at >= ? ORDER BY ended_at DESC LIMIT ?
                """, arguments: [since.timeIntervalSince1970, limit])
            return try rows.map { r in
                let id: String = r["id"]
                var chips: [ActionKind: Int] = [:]
                for c in try Row.fetchAll(db, sql: "SELECT kind, COUNT(*) AS n FROM actions WHERE session_id = ? AND failed = 0 GROUP BY kind", arguments: [id]) {
                    if let k = ActionKind(rawValue: c["kind"]) { chips[k] = c["n"] }
                }
                return SessionRow(id: id, agent: r["agent"], project: r["project"],
                                  startedAt: (r["started_at"] as Double?).map(Date.init(timeIntervalSince1970:)),
                                  endedAt: (r["ended_at"] as Double?).map(Date.init(timeIntervalSince1970:)),
                                  promptCount: r["prompts"], chips: chips)
            }
        }
    }

    /// Full-text search over prompts and over what actions touched (file names, URLs, commands).
    public func search(_ query: String, limit: Int = 50) throws -> [SearchHit] {
        // Quote each word so punctuation in the user's text cannot break the FTS syntax; prefix-match the last.
        let words = query.split(whereSeparator: { $0.isWhitespace }).map { $0.replacingOccurrences(of: "\"", with: "") }.filter { !$0.isEmpty }
        guard !words.isEmpty else { return [] }
        let match = words.enumerated().map { i, w in i == words.count - 1 ? "\"\(w)\"*" : "\"\(w)\"" }.joined(separator: " ")
        return try db.read { db in
            try Row.fetchAll(db, sql: "SELECT ref, snippet(search, 0, '[', ']', '…', 12) AS snip FROM search WHERE search MATCH ? ORDER BY rank LIMIT ?",
                             arguments: [match, limit]).compactMap { r in
                let ref: String = r["ref"]
                guard let colon = ref.firstIndex(of: ":"), let id = Int64(ref[ref.index(after: colon)...]) else { return nil }
                return ref.hasPrefix("p:") ? SearchHit(promptId: id, actionId: nil, snippet: r["snip"])
                                           : SearchHit(promptId: nil, actionId: id, snippet: r["snip"])
            }
        }
    }
}
