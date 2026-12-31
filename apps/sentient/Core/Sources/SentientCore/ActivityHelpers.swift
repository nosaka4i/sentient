import Foundation

/// The periods the picker offers.
public enum Period: String, CaseIterable, Identifiable {
    case sinceLastLooked = "Since I last looked"
    case lastHour = "Last hour"
    case last24Hours = "Last 24 hours"
    case last7Days = "Last 7 days"
    case last30Days = "Last 30 days"
    case allTime = "All time"

    public var id: String { rawValue }

    /// The start of the period, or nil for all time. `lastLooked` is when the user last had the window open.
    public func start(now: Date = Date(), lastLooked: Date?) -> Date? {
        switch self {
        case .sinceLastLooked: return lastLooked
        case .lastHour: return now.addingTimeInterval(-3600)
        case .last24Hours: return now.addingTimeInterval(-24 * 3600)
        case .last7Days: return now.addingTimeInterval(-7 * 24 * 3600)
        case .last30Days: return now.addingTimeInterval(-30 * 24 * 3600)
        case .allTime: return nil
        }
    }

    /// Words after the headline number: "9 today".
    public var headlineSuffix: String {
        switch self {
        case .sinceLastLooked: return "new"
        case .lastHour: return "in the last hour"
        case .last24Hours: return "today"
        case .last7Days: return "this week"
        case .last30Days: return "this month"
        case .allTime: return "in total"
        }
    }
}

public enum AgentInfo {
    /// "claude-code" -> "Claude Code". Unknown ids are shown as they are.
    public static func name(_ id: String) -> String {
        switch id {
        case "claude-code": return "Claude Code"
        case "claude-desktop": return "Claude Desktop"
        case "codex": return "Codex"
        default: return id
        }
    }

    /// Command-line agents get a terminal glyph; desktop agents show their app's own icon (looked up by the app).
    public static func isCommandLine(_ id: String) -> Bool { id == "claude-code" || id == "codex" }

    /// The agent's mark: one of Apple's own SF Symbols, so no vendor's logo is bundled or fetched.
    public static func symbol(_ id: String) -> String {
        switch id {
        case "claude-code": return "terminal"
        case "codex": return "chevron.left.forwardslash.chevron.right"
        case "claude-desktop": return "bubble.left.and.bubble.right"
        default: return "app"
        }
    }
}

extension ActionKind {
    /// The SF Symbol for this kind of action (the same one a feed row of this kind shows).
    public var symbol: String {
        switch self {
        case .read: return "eye"
        case .created: return "plus"
        case .updated: return "pencil"
        case .removed: return "trash"
        case .moved: return "arrow.left.arrow.right"
        case .network: return "globe"
        case .sourceControl: return "arrow.triangle.branch"
        case .appCalled: return "macwindow"
        case .connector: return "puzzlepiece.extension"
        case .ranCommand: return "terminal"
        case .usedTool: return "wrench.and.screwdriver"
        }
    }
}

public enum Activity {
    /// "45 s", "11 min", "1 h 10 min".
    public static func duration(ms: Int) -> String {
        let seconds = max(0, ms / 1000)
        if seconds < 60 { return "\(seconds) s" }
        let minutes = Int((Double(seconds) / 60).rounded())
        if minutes < 60 { return "\(minutes) min" }
        let h = minutes / 60, m = minutes % 60
        return m == 0 ? "\(h) h" : "\(h) h \(m) min"
    }

    /// Feed rows grouped per agent, the agent with the most recent activity first. Row order inside a group is kept.
    public static func groupByAgent(_ rows: [FeedRow]) -> [(agent: String, rows: [FeedRow])] {
        var order: [String] = []
        var groups: [String: [FeedRow]] = [:]
        for r in rows {
            if groups[r.agent] == nil { order.append(r.agent) }
            groups[r.agent, default: []].append(r)
        }
        func latest(_ agent: String) -> Date { groups[agent]?.compactMap(\.timestamp).max() ?? .distantPast }
        return order.sorted { latest($0) > latest($1) }.map { ($0, groups[$0] ?? []) }
    }

    /// Counts of dates over `count` equal slices of `from...to`, oldest first, for the small bar graph.
    /// Dates outside the range are ignored; a zero-length range puts everything in the last slice.
    public static func buckets(_ dates: [Date], from: Date, to: Date, count: Int) -> [Int] {
        guard count > 0 else { return [] }
        var out = [Int](repeating: 0, count: count)
        let span = to.timeIntervalSince(from)
        for d in dates {
            guard d >= from, d <= to else { continue }
            let i = span <= 0 ? count - 1 : min(count - 1, Int(d.timeIntervalSince(from) / span * Double(count)))
            out[i] += 1
        }
        return out
    }
}
