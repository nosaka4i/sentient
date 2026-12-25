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
}

public enum Activity {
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
