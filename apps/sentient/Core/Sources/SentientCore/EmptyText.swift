import Foundation

/// What a page says when it has nothing to show. An empty page has two different reasons, and the
/// user needs to know which: Sentient has found nothing of this agent yet, or the chosen time range is just quiet.
public enum EmptyText {
    /// - Parameters:
    ///   - agentName: "Claude Code", "Codex" (see `AgentInfo.name`).
    ///   - savedSessions: how many sessions of this agent Sentient has saved, in any time range.
    ///   - noun: what the page lists, for the quiet-range message: "activity", "prompts", "sessions".
    public static func message(agentName: String, savedSessions: Int, noun: String) -> String {
        if savedSessions == 0 {
            return "Sentient hasn't found any \(agentName) sessions yet. Once there's \(agentName) usage, its activity will start to appear here."
        }
        return "No \(noun) in this time range. You may try adjusting to a different range."
    }
}
