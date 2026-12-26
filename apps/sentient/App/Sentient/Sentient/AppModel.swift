import AppKit
import Combine
import Foundation
import SentientCore

/// Everything the window shows, and the work of keeping it fresh: folder access, reading logs, querying.
@MainActor
final class AppModel: ObservableObject {
    @Published var hasFolder = false
    @Published var section: SidebarSection? = .activity
    @Published var feed: [FeedRow] = []
    @Published var prompts: [PromptCard] = []
    @Published var sessions: [SessionRow] = []
    @Published var agents: [String] = []
    @Published var bars: [Int] = []
    @Published var lastError: String?
    @Published var syncing = false

    /// What the user picked. Changing either reloads the feed.
    @Published var period: Period = .allTime { didSet { refresh() } }
    @Published var agentFilter: String? { didSet { refresh() } }

    /// The row open in the side panel, and the other things its prompt caused.
    @Published var selected: FeedRow? { didSet { loadSiblings() } }
    @Published var siblings: [FeedRow] = []

    /// The prompt open in the Prompts side panel, and everything it caused.
    @Published var selectedPrompt: PromptCard? { didSet { loadPromptActions() } }
    @Published var promptActions: [FeedRow] = []

    /// When set, the Prompts screen shows only this session's prompts (opened from the Sessions screen).
    @Published var sessionFilter: SessionRow? { didSet { refresh() } }

    func open(session: SessionRow) {
        selectedPrompt = nil
        sessionFilter = session
        section = .prompts
    }

    /// When the window was last opened before this launch (for "Since I last looked").
    let lastLooked: Date?

    private let store: Store?
    private var claudeRoot: URL?
    private let bookmarkKey = "claudeFolderBookmark"
    private let lastLookedKey = "lastLaunchTime"

    init() {
        let defaults = UserDefaults.standard
        lastLooked = defaults.object(forKey: lastLookedKey) as? Date
        defaults.set(Date(), forKey: lastLookedKey)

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

    var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.1.0"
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

    private func loadSiblings() {
        guard let store, let id = selected?.promptId else { siblings = []; return }
        siblings = ((try? store.actions(forPrompt: id)) ?? []).filter { $0.id != selected?.id && $0.kind != .read }
    }

    private func loadPromptActions() {
        guard let store, let id = selectedPrompt?.id else { promptActions = []; return }
        promptActions = (try? store.actions(forPrompt: id)) ?? []
    }

    /// Reads whatever is new in the logs, then reloads what the window shows.
    func refresh() {
        guard let store else { return }
        if syncing { return }
        syncing = true
        let root = claudeRoot
        let now = Date()
        let since = period.start(now: now, lastLooked: lastLooked)
        let agent = agentFilter
        let sessionId = sessionFilter?.id
        Task.detached(priority: .utility) { [weak self] in
            var failure: String?
            if let root {
                do { try LogSync.sync(claudeRoot: root, store: store) } catch { failure = "Reading logs failed: \(error.localizedDescription)" }
            }
            let feed = (try? store.feed(since: since, agent: agent)) ?? []
            let prompts = (try? store.prompts(since: since, agent: agent, sessionId: sessionId)) ?? []
            let sessions = (try? store.sessions(since: since, agent: agent)) ?? []
            let agents = (try? store.agents()) ?? []
            let dates = feed.compactMap(\.timestamp)
            let from = since ?? dates.min() ?? now
            let bars = Activity.buckets(dates, from: from, to: now, count: 10)
            await MainActor.run {
                guard let self else { return }
                self.feed = feed
                self.prompts = prompts
                self.sessions = sessions
                self.agents = agents
                self.bars = bars
                if let failure { self.lastError = failure }
                self.syncing = false
            }
        }
    }
}
