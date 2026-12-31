import Foundation
import GRDB

/// One thing that needs the user's attention: the latest action of a kind of risky access in one session,
/// with how many times it happened. Repeats of the same access (same session, reason and path) are one alert.
public struct AlertRow: Equatable, Identifiable {
    /// session + reason + path; what an acknowledgement is stored under.
    public var id: String
    public var reason: AlertReason
    public var path: String
    /// How many actions in the session did this.
    public var count: Int
    /// The latest one, for the time, the agent, and the request it came from.
    public var action: FeedRow
}

extension Store {
    private static let alertSelect = feedSelect.replacingOccurrences(of: "s.agent,", with: "s.agent, s.cwd AS session_cwd,")

    /// Alerts the user has not acknowledged, newest first, for one agent or all. They do not depend on the period
    /// filter: an alert stays until it is acknowledged.
    public func alerts(agent: String? = nil, rules: AlertRules = AlertRules()) throws -> [AlertRow] {
        try db.read { db in
            let acked = Set(try String.fetchAll(db, sql: "SELECT key FROM alert_acks"))
            var args: [DatabaseValueConvertible] = []
            var clause = " WHERE a.kind IN ('read', 'created', 'updated', 'moved', 'removed') AND a.subject IS NOT NULL"
            if let agent { clause += " AND s.agent = ?"; args.append(agent) }
            let rows = try Row.fetchAll(db, sql: Self.alertSelect + clause + " ORDER BY a.ts DESC, a.id DESC",
                                        arguments: StatementArguments(args))
            var order: [String] = []
            var found: [String: AlertRow] = [:]
            for r in rows {
                guard let feed = Self.feedRow(r),
                      let hit = rules.check(kind: feed.kind, subject: feed.subject, cwd: r["session_cwd"]) else { continue }
                let key = "\(feed.sessionId)|\(hit.reason.rawValue)|\(hit.path)"
                if acked.contains(key) { continue }
                if var existing = found[key] {
                    existing.count += 1
                    found[key] = existing
                } else {
                    order.append(key)
                    found[key] = AlertRow(id: key, reason: hit.reason, path: hit.path, count: 1, action: feed)
                }
            }
            return order.compactMap { found[$0] }
        }
    }

    /// Unacknowledged alerts per agent, for the sidebar badges.
    public func alertCounts(rules: AlertRules = AlertRules()) throws -> [String: Int] {
        var out: [String: Int] = [:]
        for a in try alerts(rules: rules) { out[a.action.agent, default: 0] += 1 }
        return out
    }

    /// The user has seen this alert and it is fine (or handled). It does not come back.
    public func acknowledge(_ alertId: String, now: Date = Date()) throws {
        try db.write { db in
            try db.execute(sql: "INSERT OR IGNORE INTO alert_acks(key, acked_at) VALUES (?, ?)",
                           arguments: [alertId, now.timeIntervalSince1970])
        }
    }
}
