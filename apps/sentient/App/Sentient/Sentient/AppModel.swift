import AppKit
import Combine
import Foundation
import SentientCore

/// Everything the window shows, and the work of keeping it fresh: folder access, reading logs, querying.
@MainActor
final class AppModel: ObservableObject {
    @Published var hasFolder = false
    @Published var tiles: [ActionKind: Int] = [:]
    @Published var prompts: [PromptCard] = []
    @Published var lastError: String?
    @Published var syncing = false
    @Published var logFileCount = 0
    @Published var latestPromptDate: Date?

    /// Summary window: the last 24 hours (the period picker comes later).
    let period: TimeInterval = 24 * 3600

    private let store: Store?
    private var claudeRoot: URL?
    private let bookmarkKey = "claudeFolderBookmark"

    init() {
        var s: Store?
        do {
            let dir = try FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask,
                                                  appropriateFor: nil, create: true).appendingPathComponent("Sentient")
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            s = try Store(path: dir.appendingPathComponent("sentient.sqlite").path)
        } catch {
            lastError = "Could not open the database: \(error.localizedDescription)"
        }
        store = s
        restoreFolder()
        refresh()
        startLoop()
    }

    // MARK: folder access

    /// The real home folder; inside the sandbox NSHomeDirectory() is the container, so ask the system.
    private var realHome: URL {
        if let pw = getpwuid(getuid()), let dir = pw.pointee.pw_dir {
            return URL(fileURLWithPath: String(cString: dir), isDirectory: true)
        }
        return URL(fileURLWithPath: NSHomeDirectory())
    }

    func grantFolder() {
        let panel = NSOpenPanel()
        panel.message = "Choose your .claude folder so Sentient can show what Claude Code did."
        panel.prompt = "Allow"
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.showsHiddenFiles = true
        panel.directoryURL = realHome.appendingPathComponent(".claude", isDirectory: true)
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            let data = try url.bookmarkData(options: .withSecurityScope, includingResourceValuesForKeys: nil, relativeTo: nil)
            UserDefaults.standard.set(data, forKey: bookmarkKey)
            use(folder: url)
            refresh()
        } catch {
            lastError = "Could not remember the folder: \(error.localizedDescription)"
        }
    }

    private func restoreFolder() {
        guard let data = UserDefaults.standard.data(forKey: bookmarkKey) else { return }
        var stale = false
        guard let url = try? URL(resolvingBookmarkData: data, options: .withSecurityScope, relativeTo: nil, bookmarkDataIsStale: &stale) else { return }
        use(folder: url)
        if stale, let fresh = try? url.bookmarkData(options: .withSecurityScope, includingResourceValuesForKeys: nil, relativeTo: nil) {
            UserDefaults.standard.set(fresh, forKey: bookmarkKey)
        }
    }

    private func use(folder: URL) {
        _ = folder.startAccessingSecurityScopedResource()
        claudeRoot = folder
        hasFolder = true
    }

    // MARK: reading and showing

    private func startLoop() {
        Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                self?.refresh()
            }
        }
    }

    /// Reads whatever is new in the logs, then reloads what the window shows.
    func refresh() {
        guard let store else { return }
        let root = claudeRoot
        let since = Date().addingTimeInterval(-period)
        if syncing { return }
        syncing = true
        Task.detached(priority: .utility) { [weak self] in
            var failure: String?
            if let root {
                do { try LogSync.sync(claudeRoot: root, store: store) } catch { failure = "Reading logs failed: \(error.localizedDescription)" }
            }
            let tiles = (try? store.tiles(since: since)) ?? [:]
            let prompts = (try? store.prompts(since: since)) ?? []
            let files = root.map { LogReader.sessionFiles(under: $0).count } ?? 0
            let latest = (try? store.prompts(since: .distantPast, limit: 1))?.first?.timestamp
            await MainActor.run {
                guard let self else { return }
                self.tiles = tiles
                self.prompts = prompts
                self.logFileCount = files
                self.latestPromptDate = latest
                if let failure { self.lastError = failure }
                self.syncing = false
            }
        }
    }
}
