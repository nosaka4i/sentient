import Foundation

/// What an agent did, in plain terms. The tiles and the prompt cards are built from these.
public enum ActionKind: String, Equatable, CaseIterable {
    case read
    case created
    case updated
    case moved
    case removed
    /// Reached the internet (web fetch or search, curl, git push or pull).
    case network
    /// Used source control (git commit, status, diff, branch...). Push, pull, fetch and clone count as network instead.
    case sourceControl
    /// Opened or drove another app (open -a, osascript).
    case appCalled
    /// Used a connector (an MCP server): email, calendar, chat...
    case connector
    /// Ran a command we have no plain verb for.
    case ranCommand
    /// Used a tool we have no plain verb for.
    case usedTool
}

public struct Action: Equatable {
    public var kind: ActionKind
    /// The file, URL, app or connector's tool the action is about, when there is one.
    public var subject: String?
    /// For connectors: the server name (for example "claude_ai_Claude_Docs").
    public var connector: String?
    /// The exact command or tool name, for the details view.
    public var detail: String?
    /// The tool reported an error.
    public var failed: Bool
    public var timestamp: Date?
    public var sessionId: String?
    public var toolUseId: String?
    /// For a failed action: why, in the tool's own words.
    public var error: String?

    public init(kind: ActionKind, subject: String? = nil, connector: String? = nil, detail: String? = nil,
                failed: Bool = false, timestamp: Date? = nil, sessionId: String? = nil, toolUseId: String? = nil,
                error: String? = nil) {
        self.error = error
        self.kind = kind
        self.subject = subject
        self.connector = connector
        self.detail = detail
        self.failed = failed
        self.timestamp = timestamp
        self.sessionId = sessionId
        self.toolUseId = toolUseId
    }
}
