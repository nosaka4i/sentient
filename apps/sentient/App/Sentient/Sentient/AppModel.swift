import AppKit
import Combine
import Foundation
import SentientCore

/// An agent whose logs we read from a folder the user allows.
enum AgentFolder: String, CaseIterable, Identifiable {
    case claudeCode = "claude-code", codex
    var id: String { rawValue }
    /// The folder's name in the home folder.
    var folderName: String { self == .claudeCode ? ".claude" : ".codex" }
    /// Where the access permission is remembered. Claude Code keeps its original key so earlier installs still work.
    var bookmarkKey: String { self == .claudeCode ? "claudeFolderBookmark" : "codexFolderBookmark" }
}

/// One place in the sidebar: a screen of one agent, or Settings.
enum SidebarItem: Hashable {
    case page(agent: String, section: SidebarSection)
    case settings
}

/// Everything the window shows, and the work of keeping it fresh: folder access, reading logs, querying.
@MainActor
final class AppModel: ObservableObject {
    @Published var hasFolder = false
    /// Which agents' folders the user has allowed, and how reading each went (for Settings).
    @Published var allowed: Set<AgentFolder> = []
    @Published var statuses: [AgentFolder: AgentStatus] = [:]
    @Published var feed: [FeedRow] = []
    @Published var prompts: [PromptCard] = []
    @Published var sessions: [SessionRow] = []
    @Published var agents: [String] = []
    @Published var bars: [Int] = []
    /// What the Activity tiles total: all actions in the period for this agent.
    @Published var counts = ActionCounts()
    /// What needs the user's attention for the open agent, and how many per agent (for the sidebar badges).
    @Published var alerts: [AlertRow] = []
    @Published var alertCounts: [String: Int] = [:]
    /// The alert open in the side panel.
    @Published var selectedAlert: AlertRow?
    @Published var lastError: String?
    @Published var syncing = false

    /// What the user picked. Changing the period reloads the lists.
    @Published var period: Period = .allTime { didSet { refresh() } }

    /// The sidebar: which agent and screen is open, and which agents are unfolded.
    @Published var selection: SidebarItem? { didSet { selectionChanged() } }
    @Published var expanded: Set<String> = []

    /// The agent every list is scoped to (nil only until the first agent shows up).
    @Published private(set) var agentFilter: String? { didSet { refresh() } }

    var section: SidebarSection {
        switch selection {
        case .page(_, let s): return s
        case .settings: return .settings
        case nil: return .activity
        }
    }

    /// Clicking an agent's name: open its Activity, unfold it, and fold the others.
    func open(agent: String) {
        if agentFilter != agent { expanded = [agent] }
        expanded.insert(agent)
        selection = .page(agent: agent, section: .activity)
    }

    /// The small arrow: fold or unfold without going anywhere. With one agent it stays unfolded.
    func toggle(agent: String) {
        guard agents.count > 1 else { return }
        if expanded.contains(agent) { expanded.remove(agent) } else { expanded.insert(agent) }
    }

    /// Go to another screen of the agent that is open.
    func show(_ s: SidebarSection) {
        if case .page(let a, _) = selection { selection = .page(agent: a, section: s) }
    }

    private let selectionKey = "lastSelection"

    private func selectionChanged() {
        guard case .page(let agent, let s) = selection else { return }
        if agentFilter != agent {
            selected = nil
            selectedAlert = nil
            selectedPrompt = nil
            sessionFilter = nil
            agentFilter = agent
        }
        expanded.insert(agent)
        UserDefaults.standard.set("\(agent)|\(s.rawValue)", forKey: selectionKey)
    }

    /// Opens something sensible once the agents are known: where the user last was, else the most recently active agent.
    private func chooseSelection() {
        if case .settings = selection { return }
        if case .page(let a, _) = selection, agents.contains(a) { return }
        guard !agents.isEmpty else { return }
        if let saved = UserDefaults.standard.string(forKey: selectionKey) {
            let parts = saved.split(separator: "|").map(String.init)
            if parts.count == 2, agents.contains(parts[0]), let s = SidebarSection(rawValue: parts[1]), s != .settings {
                selection = .page(agent: parts[0], section: s)
                return
            }
        }
        selection = .page(agent: agents[0], section: .activity)
    }

    /// The row open in the side panel, and the other things its prompt caused.
    @Published var selected: FeedRow?

    /// The prompt open in the Prompts side panel, and everything it caused.
    @Published var selectedPrompt: PromptCard? { didSet { loadPromptActions() } }
    @Published var promptActions: [FeedRow] = []

    /// When set, the Prompts screen shows only this session's prompts (opened from the Sessions screen).
    @Published var sessionFilter: SessionRow? { didSet { refresh() } }

    func open(session: SessionRow) {
        selectedPrompt = nil
        sessionFilter = session
        show(.prompts)
    }

    /// When the window was last opened before this launch (for "Since I last looked").
    let lastLooked: Date?

    /// Something changed while a refresh was running; run once more when it ends.
    private var refreshAgain = false

    private let store: Store?
    private var roots: [AgentFolder: URL] = [:]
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
        restoreFolders()
        refresh()
        startLoop()
    }

    var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.5.0"
    }

    /// What an empty page says: nothing found of this agent yet, or just a quiet time range.
    func emptyText(noun: String) -> String {
        let saved = agentFilter.flatMap { AgentFolder(rawValue: $0) }.flatMap { statuses[$0]?.sessions } ?? 0
        let name = agentFilter.map { AgentInfo.name($0) } ?? "your agent"
        return EmptyText.message(agentName: name, savedSessions: saved, noun: noun)
    }

    // MARK: folder access

    /// The real home folder; inside the sandbox NSHomeDirectory() is the container, so ask the system.
    private var realHome: URL {
        if let pw = getpwuid(getuid()), let dir = pw.pointee.pw_dir {
            return URL(fileURLWithPath: String(cString: dir), isDirectory: true)
        }
        return URL(fileURLWithPath: NSHomeDirectory())
    }

    /// The user picks a folder for each agent they use: its logs live there. One is enough to start.
    func grantFolder(_ agent: AgentFolder) {
        let panel = NSOpenPanel()
        panel.message = "Choose your \(agent.folderName) folder so Sentient can show what \(AgentInfo.name(agent.rawValue)) did."
        panel.prompt = "Allow"
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.showsHiddenFiles = true
        panel.directoryURL = realHome.appendingPathComponent(agent.folderName, isDirectory: true)
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            let data = try url.bookmarkData(options: .withSecurityScope, includingResourceValuesForKeys: nil, relativeTo: nil)
            UserDefaults.standard.set(data, forKey: agent.bookmarkKey)
            use(folder: url, for: agent)
            selection = .settings   // stay on Settings so the user can connect the next agent
            refresh()
        } catch {
            lastError = "Could not remember the folder: \(error.localizedDescription)"
        }
    }

    /// "Don't allow": stop reading this agent's folder and forget the permission. What was saved stays.
    func stopAllowing(_ agent: AgentFolder) {
        roots[agent]?.stopAccessingSecurityScopedResource()
        roots[agent] = nil
        UserDefaults.standard.removeObject(forKey: agent.bookmarkKey)
        allowed.remove(agent)
        refresh()
    }

    /// "Delete data": erase what was saved from this agent only. It is read again from the start if allowed later.
    func deleteData(_ agent: AgentFolder) {
        guard !allowed.contains(agent) else { return }
        do { try store?.deleteData(agent: agent.rawValue) } catch { lastError = "Could not delete: \(error.localizedDescription)" }
        refresh()
    }

    private func restoreFolders() {
        for agent in AgentFolder.allCases {
            guard let data = UserDefaults.standard.data(forKey: agent.bookmarkKey) else { continue }
            var stale = false
            guard let url = try? URL(resolvingBookmarkData: data, options: .withSecurityScope, relativeTo: nil, bookmarkDataIsStale: &stale) else { continue }
            use(folder: url, for: agent)
            if stale, let fresh = try? url.bookmarkData(options: .withSecurityScope, includingResourceValuesForKeys: nil, relativeTo: nil) {
                UserDefaults.standard.set(fresh, forKey: agent.bookmarkKey)
            }
        }
    }

    private func use(folder: URL, for agent: AgentFolder) {
        _ = folder.startAccessingSecurityScopedResource()
        roots[agent] = folder
        allowed.insert(agent)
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

    /// The user has seen this alert and it is fine. It leaves the list and the badge count drops.
    func acknowledge(_ alert: AlertRow) {
        guard let store else { return }
        try? store.acknowledge(alert.id)
        if selectedAlert?.id == alert.id { selectedAlert = nil }
        alerts.removeAll { $0.id == alert.id }
        alertCounts[alert.action.agent] = max(0, (alertCounts[alert.action.agent] ?? 1) - 1)
        refresh()
    }

    private func loadPromptActions() {
        guard let store, let id = selectedPrompt?.id else { promptActions = []; return }
        promptActions = (try? store.actions(forPrompt: id)) ?? []
    }

    /// Reads whatever is new in the logs, then reloads what the window shows.
    func refresh() {
        guard let store else { return }
        if syncing { refreshAgain = true; return }
        syncing = true
        let claudeRoot = roots[.claudeCode]
        let codexRoot = roots[.codex]
        let connected = AgentFolder.allCases.filter { allowed.contains($0) }.map(\.rawValue)
        let now = Date()
        let since = period.start(now: now, lastLooked: lastLooked)
        let agent = agentFilter
        let sessionId = sessionFilter?.id
        Task.detached(priority: .utility) { [weak self] in
            var failure: String?
            if let claudeRoot {
                do { try LogSync.sync(claudeRoot: claudeRoot, store: store) } catch { failure = "Reading Claude Code logs failed: \(error.localizedDescription)" }
            }
            if let codexRoot {
                do { try LogSync.sync(codexRoot: codexRoot, store: store) } catch { failure = "Reading Codex logs failed: \(error.localizedDescription)" }
            }
            var statuses: [AgentFolder: AgentStatus] = [:]
            for a in AgentFolder.allCases { statuses[a] = try? store.agentStatus(agent: a.rawValue) }
            let feed = (try? store.feed(since: since, agent: agent)) ?? []
            let prompts = (try? store.prompts(since: since, agent: agent, sessionId: sessionId)) ?? []
            let sessions = (try? store.sessions(since: since, agent: agent)) ?? []
            // Every connected agent is listed, even before anything of it has been read, so connecting one shows up.
            var ids = (try? store.agents()) ?? []
            for id in connected where !ids.contains(id) { ids.append(id) }
            let agents = ids
            let tileCounts = (try? store.actionCounts(since: since, agent: agent)) ?? ActionCounts()
            let rules = AlertRules()
            let allAlerts = (try? store.alerts(rules: rules)) ?? []
            var counts: [String: Int] = [:]
            for a in allAlerts { counts[a.action.agent, default: 0] += 1 }
            let alerts = allAlerts.filter { $0.action.agent == agent }
            let dates = feed.compactMap(\.timestamp)
            let from = since ?? dates.min() ?? now
            let bars = Activity.buckets(dates, from: from, to: now, count: 10)
            await MainActor.run {
                guard let self else { return }
                self.feed = feed
                self.prompts = prompts
                self.sessions = sessions
                self.agents = agents
                // Past the first screen while any agent is allowed or still has saved data to browse.
                self.hasFolder = !self.allowed.isEmpty || !agents.isEmpty
                self.alerts = alerts
                self.alertCounts = counts
                self.bars = bars
                self.counts = tileCounts
                self.statuses = statuses
                if let failure { self.lastError = failure }
                self.syncing = false
                self.chooseSelection()
                if self.refreshAgain { self.refreshAgain = false; self.refresh() }
            }
        }
    }
}
