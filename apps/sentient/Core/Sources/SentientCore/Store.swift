import Foundation
import GRDB

/// How reading one agent's logs went, in two numbers.
public struct AgentStatus: Equatable {
    public var sessions: Int
    public var unrecognised: Int
    /// When the agent last did something that Sentient has saved (its newest prompt or action), if anything.
    public var lastActivity: Date?
    public init(sessions: Int, unrecognised: Int, lastActivity: Date? = nil) {
        self.sessions = sessions; self.unrecognised = unrecognised; self.lastActivity = lastActivity
    }
}

/// The app's database: the original log lines we kept, and the sessions, prompts and actions built from them.
/// Every record carries a user id and a machine id (random, made on first open, kept in `meta`) so a later
/// push to a central place needs no migration.
public final class Store {
    let db: DatabaseQueue
    public let userId: String
    public let machineId: String
    private var mappers: [String: ActionMapper] = [:]   // per log file, restored from pending_calls

    /// A path, or nil for an in-memory database (tests).
    public init(path: String?) throws {
        db = try path.map { try DatabaseQueue(path: $0) } ?? DatabaseQueue()
        try Store.migrator.migrate(db)
        (userId, machineId) = try db.write { db in
            func ensure(_ key: String) throws -> String {
                if let v = try String.fetchOne(db, sql: "SELECT value FROM meta WHERE key = ?", arguments: [key]) { return v }
                let v = UUID().uuidString
                try db.execute(sql: "INSERT INTO meta(key, value) VALUES (?, ?)", arguments: [key, v])
                return v
            }
            return (try ensure("user_id"), try ensure("machine_id"))
        }
    }

    static var migrator: DatabaseMigrator {
        var m = DatabaseMigrator()
        m.registerMigration("v1") { db in
            try db.execute(sql: """
                CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);

                CREATE TABLE log_files(
                    path TEXT PRIMARY KEY, agent TEXT NOT NULL, offset INTEGER NOT NULL, updated_at REAL NOT NULL);

                -- The original log lines we kept (only those that carry something we show, plus unknown types).
                CREATE TABLE raw_lines(
                    id INTEGER PRIMARY KEY, file TEXT NOT NULL, offset INTEGER NOT NULL, line TEXT NOT NULL,
                    sha256 TEXT NOT NULL, captured_at REAL NOT NULL, user_id TEXT NOT NULL, machine_id TEXT NOT NULL);

                CREATE TABLE sessions(
                    id TEXT PRIMARY KEY, agent TEXT NOT NULL, cwd TEXT, project TEXT,
                    started_at REAL, ended_at REAL, user_id TEXT NOT NULL, machine_id TEXT NOT NULL);

                CREATE TABLE prompts(
                    id INTEGER PRIMARY KEY, session_id TEXT NOT NULL, uuid TEXT, text TEXT NOT NULL, ts REAL,
                    duration_ms INTEGER, raw_id INTEGER, user_id TEXT NOT NULL, machine_id TEXT NOT NULL);
                CREATE INDEX prompts_ts ON prompts(ts);
                CREATE INDEX prompts_session ON prompts(session_id, id);

                CREATE TABLE actions(
                    id INTEGER PRIMARY KEY, session_id TEXT, prompt_id INTEGER, kind TEXT NOT NULL,
                    subject TEXT, connector TEXT, detail TEXT, failed INTEGER NOT NULL, ts REAL,
                    tool_use_id TEXT, raw_id INTEGER, user_id TEXT NOT NULL, machine_id TEXT NOT NULL);
                CREATE INDEX actions_ts ON actions(ts);
                CREATE INDEX actions_kind_ts ON actions(kind, ts);
                CREATE INDEX actions_prompt ON actions(prompt_id);

                CREATE TABLE unknown_types(type TEXT PRIMARY KEY, count INTEGER NOT NULL);
                CREATE TABLE pending_calls(tool_use_id TEXT PRIMARY KEY, file TEXT NOT NULL, json TEXT NOT NULL);

                -- Full-text search over prompts and over what actions touched.
                CREATE VIRTUAL TABLE search USING fts5(content, ref UNINDEXED);
                """)
        }
        // Why an action failed, in the tool's own words. Rows saved before this have none.
        m.registerMigration("v2-action-error") { db in
            try db.execute(sql: "ALTER TABLE actions ADD COLUMN error TEXT")
        }
        // Alerts the user has acknowledged. The key is session + reason + path, so repeats of the same thing clear together.
        m.registerMigration("v3-alert-acks") { db in
            try db.execute(sql: "CREATE TABLE alert_acks(key TEXT PRIMARY KEY, acked_at REAL NOT NULL)")
        }
        // Which agent's log an unrecognised record type came from, so Settings can say it per agent.
        m.registerMigration("v4-unknown-agent") { db in
            try db.execute(sql: "ALTER TABLE unknown_types ADD COLUMN agent TEXT NOT NULL DEFAULT 'claude-code'")
        }
        // Reading a line twice must not count it twice (a log moved or rewritten is read from the start again).
        // First remove any copies already stored (keeping the oldest), then make repeats impossible.
        // Unrecognised record types are now counted per agent: the same type from two agents is two rows.
        m.registerMigration("v5-no-duplicates") { db in
            try db.execute(sql: """
                -- One tool call can do several things (rm a b), so an action is told apart by tool id, kind and subject.
                DELETE FROM search WHERE ref IN (
                    SELECT 'a:' || id FROM actions WHERE tool_use_id IS NOT NULL AND id NOT IN
                        (SELECT MIN(id) FROM actions WHERE tool_use_id IS NOT NULL
                         GROUP BY session_id, tool_use_id, kind, COALESCE(subject, '')));
                DELETE FROM actions WHERE tool_use_id IS NOT NULL AND id NOT IN
                    (SELECT MIN(id) FROM actions WHERE tool_use_id IS NOT NULL
                     GROUP BY session_id, tool_use_id, kind, COALESCE(subject, ''));
                DELETE FROM search WHERE ref IN (
                    SELECT 'p:' || id FROM prompts WHERE uuid IS NOT NULL AND id NOT IN
                        (SELECT MIN(id) FROM prompts WHERE uuid IS NOT NULL GROUP BY session_id, uuid));
                DELETE FROM prompts WHERE uuid IS NOT NULL AND id NOT IN
                    (SELECT MIN(id) FROM prompts WHERE uuid IS NOT NULL GROUP BY session_id, uuid);
                DELETE FROM raw_lines WHERE id NOT IN (SELECT MIN(id) FROM raw_lines GROUP BY file, offset);

                CREATE UNIQUE INDEX prompts_once ON prompts(session_id, uuid) WHERE uuid IS NOT NULL;
                CREATE UNIQUE INDEX actions_once ON actions(session_id, tool_use_id, kind, COALESCE(subject, ''))
                    WHERE tool_use_id IS NOT NULL;
                CREATE UNIQUE INDEX raw_lines_once ON raw_lines(file, offset);

                CREATE TABLE unknown_types_new(
                    type TEXT NOT NULL, agent TEXT NOT NULL, count INTEGER NOT NULL, PRIMARY KEY(type, agent));
                INSERT INTO unknown_types_new(type, agent, count) SELECT type, agent, count FROM unknown_types;
                DROP TABLE unknown_types;
                ALTER TABLE unknown_types_new RENAME TO unknown_types;
                """)
        }
        return m
    }

    // MARK: - positions

    /// Where we stopped reading this file (bytes), or 0 for a file we have not seen.
    public func offset(of file: String) throws -> Int {
        try db.read { db in
            try Int.fetchOne(db, sql: "SELECT offset FROM log_files WHERE path = ?", arguments: [file]) ?? 0
        }
    }

    // MARK: - ingest

    public struct LogLine {
        public var offset: Int
        public var data: Data
        public init(offset: Int, data: Data) { self.offset = offset; self.data = data }
    }

    /// Stores a batch of whole lines read from `file` and moves the file's position to `newOffset`, in one transaction.
    public func ingest(file: String, agent: String = "claude-code", lines: [LogLine], newOffset: Int, now: Date = Date()) throws {
        var mapper = try mapper(for: file)
        let sessionId = CodexParser.sessionId(fromFile: file)
        try db.write { db in
            let uid = userId, mid = machineId
            var lastPrompt: [String: Int64] = [:]

            func promptId(_ session: String?) throws -> Int64? {
                guard let s = session else { return nil }
                if let id = lastPrompt[s] { return id }
                let id = try Int64.fetchOne(db, sql: "SELECT id FROM prompts WHERE session_id = ? ORDER BY id DESC LIMIT 1", arguments: [s])
                if let id = id { lastPrompt[s] = id }
                return id
            }
            func touchSession(_ meta: RecordMeta) throws {
                guard let s = meta.sessionId else { return }
                let project = meta.cwd.map { ($0 as NSString).lastPathComponent }
                let t = meta.timestamp?.timeIntervalSince1970
                try db.execute(sql: """
                    INSERT INTO sessions(id, agent, cwd, project, started_at, ended_at, user_id, machine_id)
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                    ON CONFLICT(id) DO UPDATE SET
                        cwd = COALESCE(sessions.cwd, excluded.cwd),
                        project = COALESCE(sessions.project, excluded.project),
                        started_at = MIN(COALESCE(sessions.started_at, excluded.started_at), COALESCE(excluded.started_at, sessions.started_at)),
                        ended_at = MAX(COALESCE(sessions.ended_at, excluded.ended_at), COALESCE(excluded.ended_at, sessions.ended_at))
                    """, arguments: [s, agent, meta.cwd, project, t, t, uid, mid])
            }

            for line in lines {
                let events = agent == CodexParser.agentName
                    ? CodexParser.parse(line: line.data, sessionId: sessionId)
                    : ClaudeCodeParser.parse(line: line.data)
                // Keep the original line when it carries something we show, or is a type we have not seen.
                let keep = events.contains { e in
                    switch e {
                    case .ignored: return false
                    default: return true
                    }
                }
                var rawId: Int64? = nil
                if keep {
                    try db.execute(sql: """
                        INSERT OR IGNORE INTO raw_lines(file, offset, line, sha256, captured_at, user_id, machine_id)
                        VALUES (?, ?, ?, ?, ?, ?, ?)
                        """, arguments: [file, line.offset, String(decoding: line.data, as: UTF8.self),
                                         Hash.sha256Hex(line.data), now.timeIntervalSince1970, uid, mid])
                    rawId = db.changesCount > 0
                        ? db.lastInsertedRowID
                        : try Int64.fetchOne(db, sql: "SELECT id FROM raw_lines WHERE file = ? AND offset = ?", arguments: [file, line.offset])
                }

                for event in events {
                    switch event {
                    case let .prompt(text, meta):
                        guard !meta.isSidechain, let session = meta.sessionId else { continue }
                        try touchSession(meta)
                        try db.execute(sql: """
                            INSERT OR IGNORE INTO prompts(session_id, uuid, text, ts, raw_id, user_id, machine_id)
                            VALUES (?, ?, ?, ?, ?, ?, ?)
                            """, arguments: [session, meta.uuid, text, meta.timestamp?.timeIntervalSince1970, rawId, uid, mid])
                        // Already stored (the same line read again): nothing to add, but later actions still belong to it.
                        guard db.changesCount > 0 else {
                            if let u = meta.uuid, let old = try Int64.fetchOne(db, sql: "SELECT id FROM prompts WHERE session_id = ? AND uuid = ?", arguments: [session, u]) {
                                lastPrompt[session] = old
                            }
                            continue
                        }
                        let id = db.lastInsertedRowID
                        lastPrompt[session] = id
                        try db.execute(sql: "INSERT INTO search(content, ref) VALUES (?, ?)", arguments: [text, "p:\(id)"])

                    case let .sessionStart(meta):
                        try touchSession(meta)

                    case let .turnEnd(ms, meta):
                        try touchSession(meta)
                        if let id = try promptId(meta.sessionId) {
                            try db.execute(sql: "UPDATE prompts SET duration_ms = ? WHERE id = ?", arguments: [ms, id])
                        }

                    case let .toolCall(call, meta):
                        try touchSession(meta)
                        _ = mapper.feed(.toolCall(call, meta: meta))

                    case let .toolResult(result, meta):
                        for a in mapper.feed(.toolResult(result, meta: meta)) {
                            try insert(action: a, promptId: try promptId(a.sessionId), rawId: rawId, db: db, uid: uid, mid: mid)
                        }
                        _ = meta

                    case let .unknown(type):
                        try db.execute(sql: """
                            INSERT INTO unknown_types(type, count, agent) VALUES (?, 1, ?)
                            ON CONFLICT(type, agent) DO UPDATE SET count = count + 1
                            """, arguments: [type, agent])

                    case .ignored, .malformed:
                        break
                    }
                }
            }

            // Save calls that are still waiting for a result, and the file's position.
            try db.execute(sql: "DELETE FROM pending_calls WHERE file = ?", arguments: [file])
            for p in mapper.pendingSnapshot {
                let json = String(decoding: try JSONEncoder().encode(p), as: UTF8.self)
                try db.execute(sql: "INSERT OR REPLACE INTO pending_calls(tool_use_id, file, json) VALUES (?, ?, ?)", arguments: [p.call.id, file, json])
            }
            try db.execute(sql: """
                INSERT INTO log_files(path, agent, offset, updated_at) VALUES (?, ?, ?, ?)
                ON CONFLICT(path) DO UPDATE SET offset = excluded.offset, updated_at = excluded.updated_at
                """, arguments: [file, agent, newOffset, now.timeIntervalSince1970])
        }
        mappers[file] = mapper
    }

    private func insert(action a: Action, promptId: Int64?, rawId: Int64?, db: Database, uid: String, mid: String) throws {
        try db.execute(sql: """
            INSERT OR IGNORE INTO actions(session_id, prompt_id, kind, subject, connector, detail, failed, ts, tool_use_id, raw_id, user_id, machine_id, error)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """, arguments: [a.sessionId, promptId, a.kind.rawValue, a.subject, a.connector, a.detail, a.failed ? 1 : 0,
                             a.timestamp?.timeIntervalSince1970, a.toolUseId, rawId, uid, mid, a.error])
        guard db.changesCount > 0 else { return }   // the same tool call read again
        let id = db.lastInsertedRowID
        let text = [a.subject, a.detail].compactMap { $0 }.joined(separator: " ")
        if !text.isEmpty {
            try db.execute(sql: "INSERT INTO search(content, ref) VALUES (?, ?)", arguments: [text, "a:\(id)"])
        }
    }

    private func mapper(for file: String) throws -> ActionMapper {
        if let m = mappers[file] { return m }
        var m = ActionMapper()
        let rows = try db.read { db in try String.fetchAll(db, sql: "SELECT json FROM pending_calls WHERE file = ?", arguments: [file]) }
        m.restore(rows.compactMap { try? JSONDecoder().decode(ActionMapper.PendingCall.self, from: Data($0.utf8)) })
        return m
    }

    /// Unknown record types seen so far and how many times: a new agent version that adds record types shows up here.
    public func unknownTypes(agent: String? = nil) throws -> [String: Int] {
        try db.read { db in
            var out: [String: Int] = [:]
            let rows = agent == nil
                ? try Row.fetchAll(db, sql: "SELECT type, count FROM unknown_types")
                : try Row.fetchAll(db, sql: "SELECT type, count FROM unknown_types WHERE agent = ?", arguments: [agent])
            for row in rows { out[row["type"]] = row["count"] }
            return out
        }
    }

    /// What Settings shows for one agent: how many sessions were read, and how many records were not recognised.
    public func agentStatus(agent: String) throws -> AgentStatus {
        let sessions = try db.read { db in
            try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM sessions WHERE agent = ?", arguments: [agent]) ?? 0
        }
        let last = try db.read { db in
            try Double.fetchOne(db, sql: """
                SELECT MAX(ts) FROM (
                    SELECT ts FROM actions WHERE session_id IN (SELECT id FROM sessions WHERE agent = ?1)
                    UNION ALL
                    SELECT ts FROM prompts WHERE session_id IN (SELECT id FROM sessions WHERE agent = ?1))
                """, arguments: [agent])
        }
        return AgentStatus(sessions: sessions, unrecognised: try unknownTypes(agent: agent).values.reduce(0, +),
                           lastActivity: last.map { Date(timeIntervalSince1970: $0) })
    }

    /// Erases everything saved from one agent (its sessions, prompts, actions, kept log lines and read positions)
    /// and nothing of any other agent. If the agent is allowed again later, its logs are read from the start.
    public func deleteData(agent: String) throws {
        try db.write { db in
            let files = "(SELECT path FROM log_files WHERE agent = ?)"
            let sessions = "(SELECT id FROM sessions WHERE agent = ?)"
            try db.execute(sql: "DELETE FROM actions WHERE session_id IN \(sessions)", arguments: [agent])
            try db.execute(sql: "DELETE FROM prompts WHERE session_id IN \(sessions)", arguments: [agent])
            try db.execute(sql: "DELETE FROM raw_lines WHERE file IN \(files)", arguments: [agent])
            try db.execute(sql: "DELETE FROM pending_calls WHERE file IN \(files)", arguments: [agent])
            try db.execute(sql: "DELETE FROM sessions WHERE agent = ?", arguments: [agent])
            try db.execute(sql: "DELETE FROM unknown_types WHERE agent = ?", arguments: [agent])
            try db.execute(sql: "DELETE FROM log_files WHERE agent = ?", arguments: [agent])
        }
    }
}
