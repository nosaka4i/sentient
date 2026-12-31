import Foundation
#if canImport(Darwin)
import Darwin
#else
import Glibc
#endif

/// Why an action needs the user's attention.
public enum AlertReason: String, Equatable, CaseIterable {
    /// Login credentials: SSH and cloud keys, .env files, the keychain, browser profiles.
    case credentials
    /// A shell startup file (.zshrc and friends): changing one affects everything the user runs later.
    case startupFile
    /// A read of a system folder (/etc, /System, /Library).
    case systemFolder
    /// A write or delete outside the folder the session started in.
    case outsideProject
}

/// Decides whether one thing an agent did needs attention. Pure: no database, no disk.
///
/// v1 scope (docs: backlog 7c1d118): credentials and startup files (reads and writes), reads of system folders,
/// and writes or deletes outside the session's start folder. The agent's own folders and temp folders never alert.
public struct AlertRules {
    public struct Hit: Equatable {
        public var reason: AlertReason
        /// The full path, with `~` and `..` resolved.
        public var path: String
    }

    public let home: String

    public init(home: String = AlertRules.realHome()) {
        self.home = Self.normalize(home)
    }

    /// The user's real home folder. A sandboxed app's NSHomeDirectory() is its container, not this.
    public static func realHome() -> String {
        if let pw = getpwuid(getuid()), let dir = pw.pointee.pw_dir { return String(cString: dir) }
        return NSHomeDirectory()
    }

    private static let fileKinds: Set<ActionKind> = [.read, .created, .updated, .moved, .removed]

    // Relative to the home folder.
    private static let agentFolders = [".claude", ".codex", ".openclaw"]
    private static let credentialFolders = [
        ".ssh", ".aws", ".gnupg", ".azure", ".config/gcloud",
        "Library/Keychains", "Library/Cookies", "Library/Safari",
        "Library/Application Support/Google/Chrome", "Library/Application Support/Firefox",
        "Library/Application Support/Microsoft Edge", "Library/Application Support/BraveSoftware",
    ]
    private static let credentialFiles = [".netrc"]
    private static let startupFiles = [
        ".zshrc", ".zprofile", ".zshenv", ".zlogin", ".zlogout",
        ".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".profile", ".config/fish/config.fish",
    ]
    private static let tempFolders = ["/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp", "/var/folders", "/private/var/folders"]
    private static let systemFolders = ["/etc", "/private/etc", "/system", "/library"]

    /// Nil when the action is fine. `cwd` is the folder the session started in, when the log said.
    public func check(kind: ActionKind, subject: String?, cwd: String?) -> Hit? {
        guard Self.fileKinds.contains(kind), let subject, let path = resolve(subject, cwd: cwd) else { return nil }
        let low = path.lowercased()
        let lowHome = home.lowercased()

        func underHome(_ rel: String) -> Bool { Self.under(low, lowHome + "/" + rel.lowercased()) }

        if Self.agentFolders.contains(where: underHome) { return nil }
        if Self.tempFolders.contains(where: { Self.under(low, $0) }) { return nil }

        if Self.credentialFolders.contains(where: underHome)
            || Self.credentialFiles.contains(where: { low == lowHome + "/" + $0 })
            || Self.isEnvFile(path) {
            return Hit(reason: .credentials, path: path)
        }
        if Self.startupFiles.contains(where: { low == lowHome + "/" + $0.lowercased() }) {
            return Hit(reason: .startupFile, path: path)
        }
        if kind == .read {
            return Self.systemFolders.contains(where: { Self.under(low, $0) }) ? Hit(reason: .systemFolder, path: path) : nil
        }
        if let cwd, !Self.under(low, Self.normalize(cwd).lowercased()) {
            return Hit(reason: .outsideProject, path: path)
        }
        return nil
    }

    // MARK: - paths

    /// An absolute, tidy path for what the action named, or nil when it is not a file path (a URL, empty, or relative with no folder to resolve against).
    func resolve(_ subject: String, cwd: String?) -> String? {
        var p = subject.trimmingCharacters(in: .whitespacesAndNewlines)
        if p.isEmpty || p.contains("://") { return nil }
        if p == "~" || p.hasPrefix("~/") {
            p = home + p.dropFirst(1)
        } else if p == "$HOME" || p.hasPrefix("$HOME/") {
            p = home + p.dropFirst(5)
        } else if !p.hasPrefix("/") {
            guard let cwd else { return nil }
            p = cwd + "/" + p
        }
        return Self.normalize(p)
    }

    /// Collapses `.`, `..`, repeated and trailing slashes.
    static func normalize(_ path: String) -> String {
        var out: [Substring] = []
        for part in path.split(separator: "/", omittingEmptySubsequences: true) {
            if part == "." { continue }
            if part == ".." { _ = out.popLast(); continue }
            out.append(part)
        }
        return "/" + out.joined(separator: "/")
    }

    /// `path` is `folder` or inside it (both lower-case, normalized).
    static func under(_ path: String, _ folder: String) -> Bool {
        folder == "/" || path == folder || path.hasPrefix(folder + "/")
    }

    /// `.env`, `.env.local`, `.env.production`; not the checked-in samples (`.env.example`).
    static func isEnvFile(_ path: String) -> Bool {
        let name = (path as NSString).lastPathComponent.lowercased()
        guard name == ".env" || name.hasPrefix(".env.") else { return false }
        return !["example", "sample", "template", "dist"].contains(where: { name.hasSuffix("." + $0) })
    }
}
