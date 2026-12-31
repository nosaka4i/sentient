import Foundation

/// The plain words for an alert: a short title for the list, and a fixed "what this is" for the side panel.
/// The explanation says what a place is and what it is used for. It never judges the agent's intent:
/// that would need a model (backlog c491fb4).
public enum AlertText {
    /// "Read your SSH settings and keys", "Changed a file outside the project".
    public static func title(_ alert: AlertRow) -> String {
        let verb: String
        switch alert.action.kind {
        case .read: verb = "Read"
        case .created: verb = "Created"
        case .updated: verb = "Changed"
        case .moved: verb = "Moved"
        case .removed: verb = "Removed"
        default: verb = "Used"
        }
        let name = (alert.path as NSString).lastPathComponent
        switch alert.reason {
        case .credentials, .startupFile, .systemFolder:
            return "\(verb) \(place(alert.path)?.name ?? name)"
        case .outsideProject:
            return "\(verb) \(name) outside the project"
        }
    }

    /// What the place is, in plain words.
    public static func about(_ alert: AlertRow) -> String {
        if let p = place(alert.path) { return p.about }
        switch alert.reason {
        case .outsideProject: return "This is outside the folder the agent was started in."
        default: return "A place that can hold private or system settings."
        }
    }

    private struct Place { var name: String; var about: String }

    private static func place(_ path: String) -> Place? {
        let p = path.lowercased()
        func has(_ s: String) -> Bool { p.contains(s) }
        let file = (p as NSString).lastPathComponent
        if has("/.ssh/") {
            return Place(name: "your SSH settings and keys",
                         about: "Your SSH settings and keys: which remote machines you log in to, as which user, and the keys that prove it is you.")
        }
        if has("/.aws/") { return Place(name: "your AWS login details", about: "Your Amazon Web Services login details.") }
        if has("/.azure/") || has("/.config/gcloud/") {
            return Place(name: "your cloud login details", about: "Your cloud account login details.")
        }
        if has("/.gnupg/") { return Place(name: "your encryption keys", about: "Your encryption and signing keys.") }
        if has("/library/keychains") { return Place(name: "your keychain", about: "Your Mac's saved passwords and certificates.") }
        if has("/google/chrome/") || has("/firefox/") || has("/microsoft edge/") || has("/bravesoftware/")
            || has("/library/safari") || has("/library/cookies") {
            return Place(name: "your browser's saved data", about: "Your browser's saved logins, cookies and history.")
        }
        if file == ".netrc" {
            return Place(name: "your saved server logins", about: "A file that stores usernames and passwords for logging in to servers.")
        }
        if file == ".env" || file.hasPrefix(".env.") {
            return Place(name: "an .env file", about: "A file that usually holds passwords and secret keys for a project.")
        }
        if ["/.zshrc", "/.zprofile", "/.zshenv", "/.zlogin", "/.zlogout", "/.bashrc", "/.bash_profile", "/.bash_login",
            "/.bash_logout", "/.profile", "/config.fish"].contains(where: { p.hasSuffix($0) }) {
            return Place(name: "your shell startup file (\((path as NSString).lastPathComponent))",
                         about: "A file your terminal runs every time you open it. Changing it changes what runs on your Mac later.")
        }
        if p.hasPrefix("/etc/") || p.hasPrefix("/private/etc/") || p.hasPrefix("/system/") || p.hasPrefix("/library/") {
            return Place(name: "a system file (\((path as NSString).lastPathComponent))",
                         about: "Part of the Mac's own settings, outside your files.")
        }
        return nil
    }
}
