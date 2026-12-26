import Foundation

/// The plain words and icon for one feed row. Kept in Core so the wording is tested without the UI.
public struct FeedText: Equatable {
    /// The verb: "Created", or "Tried to remove" for an action that did not happen.
    public var verb: String
    /// What it was about: a file name, a site, an app. Shown after the verb.
    public var detail: String?
    /// The second line: folder, address, tool.
    public var subtitle: String?
    /// An SF Symbol name for the round icon.
    public var symbol: String
}

extension FeedRow {
    public var text: FeedText {
        let subject = self.subject ?? ""
        let verb: String
        var detail: String?
        var subtitle: String?
        let symbol: String

        switch kind {
        case .read:
            verb = failed ? "Tried to read" : "Read"; symbol = "eye"
            (detail, subtitle) = (FeedRow.fileName(subject), FeedRow.folderName(subject))
        case .created:
            verb = failed ? "Tried to create" : "Created"; symbol = "plus"
            (detail, subtitle) = (FeedRow.fileName(subject), FeedRow.folderName(subject))
        case .updated:
            verb = failed ? "Tried to update" : "Updated"; symbol = "pencil"
            (detail, subtitle) = (FeedRow.fileName(subject), FeedRow.folderName(subject))
        case .removed:
            verb = failed ? "Tried to remove" : "Removed"; symbol = "trash"
            (detail, subtitle) = (FeedRow.fileName(subject), FeedRow.folderName(subject))
        case .moved:
            verb = failed ? "Tried to move" : "Moved"; symbol = "arrow.left.arrow.right"
            detail = FeedRow.fileName(subject)
            subtitle = FeedRow.folderName(subject).map { "to \($0)" }
        case .network:
            verb = failed ? "Tried to visit" : "Visited"; symbol = "globe"
            if let host = FeedRow.host(subject) {
                detail = host
                let address = FeedRow.address(subject)
                subtitle = address == host ? nil : address
            } else {
                detail = subject.isEmpty ? nil : subject
            }
        case .sourceControl:
            verb = "Source control"; symbol = "arrow.triangle.branch"
            detail = subject.isEmpty ? nil : subject
        case .appCalled:
            verb = failed ? "Tried to open" : "Opened"; symbol = "macwindow"
            detail = subject.isEmpty ? nil : subject
        case .connector:
            verb = failed ? "Tried to use" : "Used"; symbol = "puzzlepiece.extension"
            detail = connector.map(FeedRow.connectorName)
            subtitle = subject.isEmpty ? nil : subject
        case .ranCommand:
            verb = failed ? "Tried to run a command" : "Ran a command"; symbol = "terminal"
            detail = nil
            subtitle = self.detail.map { String($0.prefix(80)) }
        case .usedTool:
            verb = failed ? "Tried to use" : "Used"; symbol = "wrench.and.screwdriver"
            detail = subject.isEmpty ? nil : subject
        }
        return FeedText(verb: verb, detail: detail, subtitle: subtitle, symbol: failed ? "exclamationmark.triangle" : symbol)
    }

    static func fileName(_ path: String) -> String? {
        let name = (path as NSString).lastPathComponent
        return name.isEmpty ? nil : name
    }

    static func folderName(_ path: String) -> String? {
        let name = ((path as NSString).deletingLastPathComponent as NSString).lastPathComponent
        return name.isEmpty || name == "/" ? nil : name
    }

    /// "https://www.example.com/a?x=1" -> "example.com". Nil when it is not an address.
    static func host(_ url: String) -> String? {
        guard url.contains("://"), let host = URLComponents(string: url)?.host, !host.isEmpty else { return nil }
        return host.hasPrefix("www.") ? String(host.dropFirst(4)) : host
    }

    /// The address without the scheme and without the query, for the second line.
    static func address(_ url: String) -> String {
        guard let c = URLComponents(string: url), let host = c.host else { return url }
        let h = host.hasPrefix("www.") ? String(host.dropFirst(4)) : host
        let path = c.path == "/" ? "" : c.path
        return h + path
    }

    /// "claude_ai_Google_Calendar" -> "Google Calendar".
    static func connectorName(_ server: String) -> String {
        var s = server
        if s.hasPrefix("claude_ai_") { s = String(s.dropFirst("claude_ai_".count)) }
        return s.replacingOccurrences(of: "_", with: " ").replacingOccurrences(of: "-", with: " ")
    }
}
