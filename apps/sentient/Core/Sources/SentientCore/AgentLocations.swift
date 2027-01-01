import Foundation

/// Where an agent's program and data live, and how Sentient tells whether the agent is installed.
/// The program is only looked for, never run: it is a check that the agent is there.
public enum AgentLocations {
    /// "claude-code" -> "claude", "codex" -> "codex".
    public static func programName(for agent: String) -> String? {
        switch agent {
        case "claude-code": return "claude"
        case "codex": return "codex"
        default: return nil
        }
    }

    /// The agent's default data folder name in the home folder.
    public static func dataFolderName(for agent: String) -> String? {
        switch agent {
        case "claude-code": return ".claude"
        case "codex": return ".codex"
        default: return nil
        }
    }

    /// The folder inside the data folder that holds the session logs (the only part Sentient reads).
    public static func logsFolderName(for agent: String) -> String? {
        switch agent {
        case "claude-code": return "projects"
        case "codex": return "sessions"
        default: return nil
        }
    }

    /// Where these programs normally are: the native installers, Homebrew, and the one common npm spot.
    /// A program anywhere else is pointed out by the user ("Locate…").
    public static func programFolders(home: URL) -> [URL] {
        [
            home.appendingPathComponent(".local/bin", isDirectory: true),
            home.appendingPathComponent(".claude/local", isDirectory: true),
            URL(fileURLWithPath: "/opt/homebrew/bin", isDirectory: true),
            URL(fileURLWithPath: "/usr/local/bin", isDirectory: true),
            home.appendingPathComponent(".npm-global/bin", isDirectory: true),
        ]
    }

    /// The first executable file called `name` in `folders`, or nil.
    public static func findProgram(named name: String, in folders: [URL], fileManager: FileManager = .default) -> URL? {
        for folder in folders {
            let candidate = folder.appendingPathComponent(name)
            if isProgram(candidate, fileManager: fileManager) { return candidate }
        }
        return nil
    }

    /// Whether a file the user picked can stand for this agent's program: the right name, a real executable file.
    public static func acceptsProgram(_ url: URL, for agent: String, fileManager: FileManager = .default) -> Bool {
        guard let name = programName(for: agent), url.lastPathComponent == name else { return false }
        return isProgram(url, fileManager: fileManager)
    }

    /// Whether a folder the user picked looks like this agent's data folder: it has the default name,
    /// or it holds the logs folder. (A fresh install has neither a logs folder yet, so the name counts too.)
    public static func acceptsDataFolder(_ url: URL, for agent: String, fileManager: FileManager = .default) -> Bool {
        var isDir: ObjCBool = false
        guard fileManager.fileExists(atPath: url.path, isDirectory: &isDir), isDir.boolValue else { return false }
        if url.lastPathComponent == dataFolderName(for: agent) { return true }
        guard let logs = logsFolderName(for: agent) else { return false }
        var logsIsDir: ObjCBool = false
        return fileManager.fileExists(atPath: url.appendingPathComponent(logs).path, isDirectory: &logsIsDir) && logsIsDir.boolValue
    }

    private static func isProgram(_ url: URL, fileManager: FileManager) -> Bool {
        var isDir: ObjCBool = false
        return fileManager.fileExists(atPath: url.path, isDirectory: &isDir) && !isDir.boolValue
            && fileManager.isExecutableFile(atPath: url.path)
    }
}

/// What the setup page knows about an agent on this machine.
public enum AgentInstallState: Equatable {
    /// Neither the program nor its data folder is here. The card offers "Locate…".
    case notInstalled
    /// The program is here, but its data folder is not: installed, not used yet. Allow is offered.
    case installedNotUsed
    /// Its data folder exists: it has been used. Allow is offered.
    case ready

    /// Installed means the program is there. Leftover logs without the program (it was uninstalled, or is
    /// somewhere unusual) still read "not installed"; "Locate…" fixes the unusual case.
    public static func of(programFound: Bool, dataFolderFound: Bool) -> AgentInstallState {
        guard programFound else { return .notInstalled }
        return dataFolderFound ? .ready : .installedNotUsed
    }
}
