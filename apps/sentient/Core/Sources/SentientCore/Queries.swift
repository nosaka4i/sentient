import Foundation
import GRDB

// What the screens ask for: tile counts, prompt cards, sessions, search.

public struct PromptCard: Equatable {
    public var id: Int64
    public var text: String
    public var timestamp: Date?
    public var durationMs: Int?
    public var sessionId: String
    public var agent: String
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
    public var failedCount: Int
}

/// Totals for the tiles: actions that worked, per kind, and how many failed.
public struct ActionCounts: Equatable {
    public var kinds: [ActionKind: Int] = [:]
    public var failed = 0
    public init() {}
}

public struct SearchHit: Equatable {
    public var promptId: Int64?
    public var actionId: Int64?
    public var snippet: String
}

/// One line of the activity feed: a single thing an agent did, with where it came from.
public struct FeedRow: Equatable, Identifiable {
    public var id: Int64
    public var kind: ActionKind
    public var subject: String?
    public var connector: String?
    public var detail: String?
    public var failed: Bool
    public var timestamp: Date?
    public var agent: String
    public var project: String?
    public var sessionId: String
    public var promptId: Int64?
    /// What the user asked, for the side panel.
    public var promptText: String?
    /// For a failed action: why, in the tool's own words.
    public var error: String? = nil
}

extension Store {
    static let feedSelect = """
        SELECT a.id, a.kind, a.subject, a.connector, a.detail, a.failed, a.ts, a.session_id, a.prompt_id, a.error,
               s.agent, s.project, p.text AS prompt_text
        FROM actions a
        LEFT JOIN sessions s ON s.id = a.session_id
        LEFT JOIN prompts p ON p.id = a.prompt_id
        """

    static func feedRow(_ r: Row) -> FeedRow? {
        guard let kind = ActionKind(rawValue: r["kind"]) else { return nil }
        return FeedRow(id: r["id"], kind: kind, subject: r["subject"], connector: r["connector"], detail: r["detail"],
                       failed: (r["failed"] as Int) != 0,
                       timestamp: (r["ts"] as Double?).map(Date.init(timeIntervalSince1970:)),
                       agent: (r["agent"] as String?) ?? "", project: r["project"], sessionId: r["session_id"] ?? "",
                       promptId: r["prompt_id"], promptText: r["prompt_text"], error: r["error"])
    }

    /// The activity feed, newest first. `since` nil means all time. Plain reads are left out unless asked for:
    /// they are routine and would drown out what changed.
    public func feed(since: Date?, agent: String? = nil, includeReads: Bool = false, limit: Int = 500) throws -> [FeedRow] {
        try db.read { db in
            var where_: [String] = []
            var args: [DatabaseValueConvertible] = []
            if let since { where_.append("a.ts >= ?"); args.append(since.timeIntervalSince1970) }
            if let agent { where_.append("s.agent = ?"); args.append(agent) }
            if !includeReads { where_.append("a.kind != 'read'") }
            let clause = where_.isEmpty ? "" : " WHERE " + where_.joined(separator: " AND ")
            args.append(limit)
            let rows = try Row.fetchAll(db, sql: Store.feedSelect + clause + " ORDER BY a.ts DESC, a.id DESC LIMIT ?",
                                        arguments: StatementArguments(args))
            return rows.compactMap(Store.feedRow)
        }
    }

    /// Everything one prompt caused, in order, for the side panel (reads included).
    public func actions(forPrompt promptId: Int64) throws -> [FeedRow] {
        try db.read { db in
            try Row.fetchAll(db, sql: Store.feedSelect + " WHERE a.prompt_id = ? ORDER BY a.ts, a.id",
                             arguments: [promptId]).compactMap(Store.feedRow)
        }
    }

    /// The agents that have any activity, for the chip row.
    public func agents() throws -> [String] {
        try db.read { db in
            try String.fetchAll(db, sql: "SELECT agent FROM sessions WHERE agent != '' GROUP BY agent ORDER BY MAX(COALESCE(ended_at, started_at, 0)) DESC, agent")
        }
    }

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

    /// What the tiles total: every action in the period (reads included), per kind, plus how many failed.
    /// The same numbers on every page: Activity, Prompts and Sessions all use this one query.
    public func actionCounts(since: Date?, agent: String? = nil, sessionId: String? = nil) throws -> ActionCounts {
        try db.read { db in
            var where_: [String] = []
            var args: [DatabaseValueConvertible] = []
            if let since { where_.append("a.ts >= ?"); args.append(since.timeIntervalSince1970) }
            if let agent { where_.append("s.agent = ?"); args.append(agent) }
            if let sessionId { where_.append("a.session_id = ?"); args.append(sessionId) }
            let clause = where_.isEmpty ? "" : " WHERE " + where_.joined(separator: " AND ")
            var out = ActionCounts()
            let rows = try Row.fetchAll(db, sql: """
                SELECT a.kind, a.failed, COUNT(*) AS n FROM actions a LEFT JOIN sessions s ON s.id = a.session_id
                """ + clause + " GROUP BY a.kind, a.failed", arguments: StatementArguments(args))
            for r in rows {
                let n: Int = r["n"]
                if (r["failed"] as Int) != 0 { out.failed += n } else if let k = ActionKind(rawValue: r["kind"]) { out.kinds[k, default: 0] += n }
            }
            return out
        }
    }

    /// Prompts since a time (nil = all time), newest first, each with what it caused.
    /// Optionally only one agent's, or only one session's.
    public func prompts(since: Date?, agent: String? = nil, sessionId: String? = nil, limit: Int = 200) throws -> [PromptCard] {
        try db.read { db in
            var where_: [String] = []
            var args: [DatabaseValueConvertible] = []
            if let since { where_.append("p.ts >= ?"); args.append(since.timeIntervalSince1970) }
            if let agent { where_.append("s.agent = ?"); args.append(agent) }
            if let sessionId { where_.append("p.session_id = ?"); args.append(sessionId) }
            let clause = where_.isEmpty ? "" : " WHERE " + where_.joined(separator: " AND ")
            args.append(limit)
            let rows = try Row.fetchAll(db, sql: """
                SELECT p.id, p.text, p.ts, p.duration_ms, p.session_id, s.project, s.agent
                FROM prompts p LEFT JOIN sessions s ON s.id = p.session_id
                """ + clause + " ORDER BY p.ts DESC, p.id DESC LIMIT ?", arguments: StatementArguments(args))
            return try rows.map { r in
                let id: Int64 = r["id"]
                var chips: [ActionKind: Int] = [:]
                var failed = 0
                for c in try Row.fetchAll(db, sql: "SELECT kind, failed, COUNT(*) AS n FROM actions WHERE prompt_id = ? GROUP BY kind, failed", arguments: [id]) {
                    let n: Int = c["n"]
                    if (c["failed"] as Int) != 0 { failed += n } else if let k = ActionKind(rawValue: c["kind"]) { chips[k, default: 0] += n }
                }
                return PromptCard(id: id, text: r["text"], timestamp: (r["ts"] as Double?).map(Date.init(timeIntervalSince1970:)),
                                  durationMs: r["duration_ms"], sessionId: r["session_id"], agent: (r["agent"] as String?) ?? "",
                                  project: r["project"], chips: chips, failedCount: failed)
            }
        }
    }

    /// Sessions that had activity since a time (nil = all time), newest first. Optionally one agent's.
    public func sessions(since: Date?, agent: String? = nil, limit: Int = 200) throws -> [SessionRow] {
        try db.read { db in
            var where_: [String] = []
            var args: [DatabaseValueConvertible] = []
            if let since { where_.append("ended_at >= ?"); args.append(since.timeIntervalSince1970) }
            if let agent { where_.append("agent = ?"); args.append(agent) }
            let clause = where_.isEmpty ? "" : " WHERE " + where_.joined(separator: " AND ")
            args.append(limit)
            let rows = try Row.fetchAll(db, sql: """
                SELECT id, agent, project, started_at, ended_at,
                       (SELECT COUNT(*) FROM prompts WHERE session_id = sessions.id) AS prompts
                FROM sessions
                """ + clause + " ORDER BY ended_at DESC LIMIT ?", arguments: StatementArguments(args))
            return try rows.map { r in
                let id: String = r["id"]
                var chips: [ActionKind: Int] = [:]
                var failed = 0
                for c in try Row.fetchAll(db, sql: "SELECT kind, failed, COUNT(*) AS n FROM actions WHERE session_id = ? GROUP BY kind, failed", arguments: [id]) {
                    let n: Int = c["n"]
                    if (c["failed"] as Int) != 0 { failed += n } else if let k = ActionKind(rawValue: c["kind"]) { chips[k, default: 0] += n }
                }
                return SessionRow(id: id, agent: r["agent"], project: r["project"],
                                  startedAt: (r["started_at"] as Double?).map(Date.init(timeIntervalSince1970:)),
                                  endedAt: (r["ended_at"] as Double?).map(Date.init(timeIntervalSince1970:)),
                                  promptCount: r["prompts"], chips: chips, failedCount: failed)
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
