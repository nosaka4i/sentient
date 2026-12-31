import Foundation

/// Fields every record carries.
public struct RecordMeta: Equatable, Codable {
    public var uuid: String?
    public var sessionId: String?
    public var timestamp: Date?
    public var cwd: String?
    /// True for records written by a subagent (they belong to the parent session).
    public var isSidechain: Bool

    public init(uuid: String? = nil, sessionId: String? = nil, timestamp: Date? = nil, cwd: String? = nil, isSidechain: Bool = false) {
        self.uuid = uuid
        self.sessionId = sessionId
        self.timestamp = timestamp
        self.cwd = cwd
        self.isSidechain = isSidechain
    }
}

/// What one line of an agent log means. One line can give several events
/// (an assistant record with two tool calls gives two).
public enum LogEvent: Equatable {
    /// The user typed this.
    case prompt(text: String, meta: RecordMeta)
    /// The agent asked for a tool to run.
    case toolCall(ToolCall, meta: RecordMeta)
    /// A tool finished.
    case toolResult(ToolResult, meta: RecordMeta)
    /// The agent finished a turn; how long it took.
    case turnEnd(durationMs: Int, meta: RecordMeta)
    /// A session began (Codex says so once, at the top of its log): its id and the folder it was started in.
    case sessionStart(meta: RecordMeta)
    /// A record type we know carries nothing we show (bookkeeping).
    case ignored(type: String)
    /// A record type we have not seen before. Counted and shown, never dropped.
    case unknown(type: String)
    /// A line that is not JSON (for example a half-written last line).
    case malformed
}

public struct ToolCall: Equatable, Codable {
    /// Links the call to its result.
    public var id: String
    /// "Bash", "Edit", "Write", "Read", "WebFetch", or "mcp__<server>__<tool>".
    public var name: String
    /// The few input fields the plain-language layer needs; the full input is in the raw line.
    public var filePath: String?
    public var command: String?
    public var url: String?
    public var query: String?

    public init(id: String, name: String, filePath: String? = nil, command: String? = nil, url: String? = nil, query: String? = nil) {
        self.id = id
        self.name = name
        self.filePath = filePath
        self.command = command
        self.url = url
        self.query = query
    }
}

public struct ToolResult: Equatable {
    public var toolUseId: String
    public var isError: Bool
    /// For Write: "create" or "update" (from the record's toolUseResult).
    public var writeKind: String?
    /// For an error: what the tool said went wrong (shortened).
    public var errorText: String?

    public init(toolUseId: String, isError: Bool, writeKind: String? = nil, errorText: String? = nil) {
        self.toolUseId = toolUseId
        self.isError = isError
        self.writeKind = writeKind
        self.errorText = errorText
    }
}
