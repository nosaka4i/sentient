import Foundation

/// Turns log events into plain actions. A tool call waits for its result (which says whether it
/// failed, and for Write whether the file was created or updated), so feed events in log order.
public struct ActionMapper {
    private var pending: [String: (call: ToolCall, meta: RecordMeta)] = [:]

    public init() {}

    /// A call still waiting for its result; saved with the database so a restart between a call and its result loses nothing.
    public struct PendingCall: Codable, Equatable {
        public var call: ToolCall
        public var meta: RecordMeta
    }

    public var pendingSnapshot: [PendingCall] {
        pending.values.map { PendingCall(call: $0.call, meta: $0.meta) }
    }

    public mutating func restore(_ calls: [PendingCall]) {
        for p in calls { pending[p.call.id] = (p.call, p.meta) }
    }

    /// Feed one event; returns the actions it completes (usually none until a result arrives).
    public mutating func feed(_ event: LogEvent) -> [Action] {
        switch event {
        case let .toolCall(call, meta):
            pending[call.id] = (call, meta)
            return []
        case let .toolResult(result, _):
            guard let p = pending.removeValue(forKey: result.toolUseId) else { return [] }
            return Self.actions(for: p.call, result: result, meta: p.meta)
        default:
            return []
        }
    }

    /// Calls that never got a result (the log ended mid-run). Their outcome is unknown, so they are not marked failed.
    public mutating func flush() -> [Action] {
        let rest = pending.values.sorted { ($0.meta.timestamp ?? .distantPast) < ($1.meta.timestamp ?? .distantPast) }
        pending.removeAll()
        return rest.flatMap { Self.actions(for: $0.call, result: nil, meta: $0.meta) }
    }

    // MARK: - the mapping

    static func actions(for call: ToolCall, result: ToolResult?, meta: RecordMeta) -> [Action] {
        let failed = result?.isError ?? false
        func make(_ kind: ActionKind, subject: String? = nil, connector: String? = nil, detail: String? = nil) -> Action {
            Action(kind: kind, subject: subject, connector: connector, detail: detail, failed: failed,
                   timestamp: meta.timestamp, sessionId: meta.sessionId, toolUseId: call.id,
                   error: failed ? result?.errorText : nil)
        }

        switch call.name {
        case "Read", "NotebookRead":
            return [make(.read, subject: call.filePath)]
        case "Grep", "Glob":
            return [make(.read)]
        case "Write":
            return [make(result?.writeKind == "create" ? .created : .updated, subject: call.filePath)]
        case "Edit", "MultiEdit", "NotebookEdit":
            return [make(.updated, subject: call.filePath)]
        case "Delete":
            return [make(.removed, subject: call.filePath)]
        case "Move":
            return [make(.moved, subject: call.filePath)]
        case "WebFetch":
            return [make(.network, subject: call.url)]
        case "WebSearch":
            return [make(.network, subject: call.query)]
        case "Bash":
            let command = call.command ?? ""
            let pieces = ShellClassifier.classify(command)
            if pieces.isEmpty {
                return ShellClassifier.isOnlyNavigation(command) ? [] : [make(.ranCommand, detail: command)]
            }
            return pieces.map { make($0.kind, subject: $0.subject, detail: command) }
        case "Agent", "Task", "TodoWrite", "ToolSearch", "AskUserQuestion", "ExitPlanMode", "EnterPlanMode":
            // Bookkeeping inside the agent; a subagent's own actions come from its own log.
            return []
        default:
            if call.name.hasPrefix("mcp__") {
                let parts = call.name.components(separatedBy: "__")
                let server = parts.count > 1 ? parts[1] : call.name
                let tool = parts.count > 2 ? parts[2...].joined(separator: "__") : ""
                return [make(.connector, subject: tool, connector: server, detail: call.name)]
            }
            return [make(.usedTool, subject: call.name, detail: call.name)]
        }
    }
}
