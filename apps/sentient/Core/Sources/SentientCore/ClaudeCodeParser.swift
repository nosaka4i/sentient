import Foundation

/// Reads one line of a Claude Code session log (JSONL) into events.
public enum ClaudeCodeParser {
    /// Record types that carry nothing we show. Anything else we do not know is `.unknown`.
    static let ignoredTypes: Set<String> = [
        "mode", "permission-mode", "atis-latch", "last-prompt", "ai-title",
        "file-history-snapshot", "file-history-delta", "api-request", "api-request-blob",
        "api-request-route", "api-request-shape", "attachment", "queue-operation",
        "data-flow-records", "session-owner", "artifact-autoreact-ledger", "cost-state",
        "tools-used",
    ]

    public static func parse(line: Data) -> [LogEvent] {
        guard let any = try? JSONSerialization.jsonObject(with: line),
              let rec = any as? [String: Any] else {
            return [.malformed]
        }
        let type = rec["type"] as? String ?? ""
        let meta = RecordMeta(
            uuid: rec["uuid"] as? String,
            sessionId: rec["sessionId"] as? String,
            timestamp: (rec["timestamp"] as? String).flatMap(parseDate),
            cwd: rec["cwd"] as? String,
            isSidechain: bool(rec["isSidechain"])
        )
        switch type {
        case "user":
            return parseUser(rec, meta)
        case "assistant":
            return parseAssistant(rec, meta)
        case "system":
            if rec["subtype"] as? String == "turn_duration", let ms = int(rec["durationMs"]) {
                return [.turnEnd(durationMs: ms, meta: meta)]
            }
            return [.ignored(type: "system")]
        default:
            return [ignoredTypes.contains(type) ? .ignored(type: type) : .unknown(type: type)]
        }
    }

    // A user record is either the person's prompt (content is a string) or tool results (content is an array).
    private static func parseUser(_ rec: [String: Any], _ meta: RecordMeta) -> [LogEvent] {
        guard let message = rec["message"] as? [String: Any] else { return [.unknown(type: "user")] }
        if let text = message["content"] as? String {
            if bool(rec["isMeta"]) { return [.ignored(type: "user-meta")] }
            // After /compact, Claude Code writes a summary of the conversation as a "user" message. It is not something the person typed.
            if bool(rec["isCompactSummary"]) { return [.ignored(type: "user-compact-summary")] }
            return [.prompt(text: text, meta: meta)]
        }
        guard let blocks = message["content"] as? [[String: Any]] else { return [.unknown(type: "user")] }
        let writeKind = (rec["toolUseResult"] as? [String: Any])?["type"] as? String
        var out: [LogEvent] = []
        for b in blocks where b["type"] as? String == "tool_result" {
            guard let id = b["tool_use_id"] as? String else { continue }
            let isError = bool(b["is_error"])
            let errorText = isError ? resultText(b["content"]).map { String($0.prefix(500)) } : nil
            out.append(.toolResult(ToolResult(toolUseId: id, isError: isError, writeKind: writeKind, errorText: errorText), meta: meta))
        }
        return out.isEmpty ? [.ignored(type: "user-blocks")] : out
    }

    /// A tool result's content is either a string or a list of text blocks.
    private static func resultText(_ content: Any?) -> String? {
        let text: String
        if let s = content as? String {
            text = s
        } else if let blocks = content as? [[String: Any]] {
            text = blocks.compactMap { $0["text"] as? String }.joined(separator: "\n")
        } else {
            return nil
        }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }

    private static func parseAssistant(_ rec: [String: Any], _ meta: RecordMeta) -> [LogEvent] {
        guard let message = rec["message"] as? [String: Any],
              let blocks = message["content"] as? [[String: Any]] else { return [.ignored(type: "assistant")] }
        var out: [LogEvent] = []
        for b in blocks where b["type"] as? String == "tool_use" {
            guard let id = b["id"] as? String, let name = b["name"] as? String else { continue }
            let input = b["input"] as? [String: Any] ?? [:]
            let call = ToolCall(
                id: id,
                name: name,
                filePath: input["file_path"] as? String,
                command: input["command"] as? String,
                url: input["url"] as? String,
                query: input["query"] as? String
            )
            out.append(.toolCall(call, meta: meta))
        }
        return out.isEmpty ? [.ignored(type: "assistant")] : out
    }

    private static func bool(_ v: Any?) -> Bool {
        (v as? NSNumber)?.boolValue ?? false
    }

    private static func int(_ v: Any?) -> Int? {
        (v as? NSNumber)?.intValue
    }

    // Timestamps look like 2026-12-08T13:21:47.051Z, sometimes without the fraction.
    static func parseDate(_ s: String) -> Date? {
        let withFraction = ISO8601DateFormatter()
        withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = withFraction.date(from: s) { return d }
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        return plain.date(from: s)
    }
}
