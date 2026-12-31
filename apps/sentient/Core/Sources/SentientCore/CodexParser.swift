import Foundation

/// Reads one line of a Codex session log (`~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl`) into the same
/// events the Claude Code parser gives, so the rest of the pipeline (actions, alerts, tiles) is shared.
///
/// One Codex log file is one session, and its id is in the file name, so the caller passes it in.
/// Codex finishes a command or a file change in a single record (the call and its result together), so
/// those records give a tool call and its result at once.
public enum CodexParser {
    public static let agentName = "codex"

    /// The session id is the uuid at the end of the file name: `rollout-2026-11-09T01-05-15-<uuid>.jsonl`.
    public static func sessionId(fromFile path: String) -> String {
        let name = ((path as NSString).lastPathComponent as NSString).deletingPathExtension
        return name.count > 36 ? String(name.suffix(36)) : name
    }

    /// A subagent's log starts by replaying its parent's history, so reading it would count the parent's
    /// prompts and actions twice. The first line (`session_meta`) says whether the file is one.
    public static func isSubagentLog(firstLine: Data) -> Bool {
        guard let rec = (try? JSONSerialization.jsonObject(with: firstLine)) as? [String: Any],
              rec["type"] as? String == "session_meta",
              let payload = rec["payload"] as? [String: Any] else { return false }
        if payload["thread_source"] as? String == "subagent" { return true }
        return (payload["source"] as? [String: Any])?["subagent"] != nil
    }

    /// Record types that carry nothing we show.
    static let ignoredTypes: Set<String> = [
        "response_item", "turn_context", "world_state", "token_usage_record", "inter_agent_communication_metadata",
    ]
    /// `event_msg` kinds that carry nothing we show.
    static let ignoredEvents: Set<String> = [
        "token_count", "thread_settings_applied", "task_started", "turn_aborted",
    ]
    /// Finished items that carry nothing we show (the agent's own messages, reasoning, subagent bookkeeping).
    static let ignoredItems: Set<String> = [
        "Reasoning", "AgentMessage", "SubAgentActivity", "CollabAgentToolCall",
    ]

    public static func parse(line: Data, sessionId: String) -> [LogEvent] {
        guard let any = try? JSONSerialization.jsonObject(with: line), let rec = any as? [String: Any] else {
            return [.malformed]
        }
        let type = rec["type"] as? String ?? ""
        let ts = (rec["timestamp"] as? String).flatMap(ClaudeCodeParser.parseDate)
        let payload = rec["payload"] as? [String: Any] ?? [:]
        func meta(uuid: String? = nil, cwd: String? = nil) -> RecordMeta {
            RecordMeta(uuid: uuid, sessionId: sessionId, timestamp: ts, cwd: cwd)
        }

        switch type {
        case "session_meta":
            return [.sessionStart(meta: meta(cwd: payload["cwd"] as? String))]
        case "event_msg":
            return parseEvent(payload, meta)
        default:
            return [ignoredTypes.contains(type) ? .ignored(type: type) : .unknown(type: type)]
        }
    }

    private static func parseEvent(_ p: [String: Any], _ meta: (String?, String?) -> RecordMeta) -> [LogEvent] {
        let kind = p["type"] as? String ?? ""
        switch kind {
        case "task_complete":
            guard let ms = (p["duration_ms"] as? NSNumber)?.intValue else { return [.ignored(type: kind)] }
            return [.turnEnd(durationMs: ms, meta: meta(nil, nil))]
        case "item_completed":
            guard let item = p["item"] as? [String: Any] else { return [.unknown(type: "item_completed")] }
            return parseItem(item, meta)
        default:
            return [ignoredEvents.contains(kind) ? .ignored(type: kind) : .unknown(type: "event_msg:\(kind)")]
        }
    }

    private static func parseItem(_ item: [String: Any], _ meta: (String?, String?) -> RecordMeta) -> [LogEvent] {
        let kind = item["type"] as? String ?? ""
        let id = item["id"] as? String ?? UUID().uuidString
        switch kind {
        case "UserMessage":
            let parts = (item["content"] as? [[String: Any]] ?? []).compactMap { $0["text"] as? String }
            let text = parts.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
            return text.isEmpty ? [.ignored(type: "UserMessage")] : [.prompt(text: text, meta: meta(id, nil))]

        case "CommandExecution":
            let m = meta(nil, path(fromFileURL: item["cwd"] as? String))
            let exit = (item["exit_code"] as? NSNumber)?.intValue ?? 0
            let failed = (item["status"] as? String) == "failed" || exit != 0
            let call = ToolCall(id: id, name: "Bash", command: script(from: item["command"]))
            let output = (item["aggregated_output"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
            let error = failed ? (output?.isEmpty == false ? String(output!.prefix(500)) : "Exit code \(exit)") : nil
            return [.toolCall(call, meta: m), .toolResult(ToolResult(toolUseId: id, isError: failed, errorText: error), meta: m)]

        case "FileChange":
            let failed = (item["status"] as? String) != "completed"
            let changes = item["changes"] as? [String: Any] ?? [:]
            var out: [LogEvent] = []
            for (i, path) in changes.keys.sorted().enumerated() {
                let change = changes[path] as? [String: Any] ?? [:]
                let callId = "\(id)#\(i)"
                let move = change["move_path"] as? String
                let call: ToolCall
                var writeKind: String?
                switch change["type"] as? String {
                case "add": call = ToolCall(id: callId, name: "Write", filePath: path); writeKind = "create"
                case "delete": call = ToolCall(id: callId, name: "Delete", filePath: path)
                case "update" where move != nil: call = ToolCall(id: callId, name: "Move", filePath: move)
                default: call = ToolCall(id: callId, name: "Edit", filePath: path)
                }
                let result = ToolResult(toolUseId: callId, isError: failed, writeKind: writeKind,
                                        errorText: failed ? (item["stderr"] as? String).flatMap(shortText) : nil)
                out.append(.toolCall(call, meta: meta(nil, nil)))
                out.append(.toolResult(result, meta: meta(nil, nil)))
            }
            return out.isEmpty ? [.ignored(type: "FileChange")] : out

        case "Extension":
            guard item["kind"] as? String == "web.search" else { return [.unknown(type: "Extension:\(item["kind"] as? String ?? "")")] }
            let queries = (item["action"] as? [String: Any])?["queries"] as? [String]
            let query = (item["query"] as? String) ?? queries?.first
            let call = ToolCall(id: id, name: "WebSearch", query: query)
            return [.toolCall(call, meta: meta(nil, nil)), .toolResult(ToolResult(toolUseId: id, isError: false), meta: meta(nil, nil))]

        default:
            return [ignoredItems.contains(kind) ? .ignored(type: kind) : .unknown(type: "item:\(kind)")]
        }
    }

    /// Codex logs a command as its argument list, usually `["/bin/bash", "-lc", "<the script>"]`. The script is what ran.
    static func script(from any: Any?) -> String? {
        guard let args = any as? [String], !args.isEmpty else { return any as? String }
        if args.count >= 3, args[1].hasPrefix("-"), args[1].contains("c") { return args[2] }
        return args.joined(separator: " ")
    }

    /// Codex writes a folder as a `file://` address.
    static func path(fromFileURL s: String?) -> String? {
        guard let s, !s.isEmpty else { return nil }
        guard s.hasPrefix("file://") else { return s }
        return URL(string: s)?.path ?? String(s.dropFirst("file://".count))
    }

    private static func shortText(_ s: String) -> String? {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? nil : String(t.prefix(500))
    }
}
