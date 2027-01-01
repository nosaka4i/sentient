import AppKit
import Combine
import Foundation
import SentientCore
import SwiftUI

enum SidebarSection: String, CaseIterable, Identifiable {
    case activity = "Activity", prompts = "Prompts", sessions = "Sessions", connectors = "Connectors", settings = "Settings"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .activity: return "list.bullet"
        case .prompts: return "text.bubble"
        case .sessions: return "rectangle.stack"
        case .connectors: return "puzzlepiece.extension"
        case .settings: return "gearshape"
        }
    }
}

struct ContentView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        if model.hasFolder {
            NavigationSplitView {
                VStack(spacing: 0) {
                    List(selection: $model.selection) {
                        ForEach(model.agents, id: \.self) { agent in
                            AgentHeader(agent: agent)
                            if model.agents.count == 1 || model.expanded.contains(agent) {
                                // Identify each row by agent and screen: "Activity" alone is the same for every agent,
                                // which made the list highlight and select the wrong agent's row.
                                ForEach([SidebarSection.activity, .prompts, .sessions, .connectors].map { SidebarItem.page(agent: agent, section: $0) }, id: \.self) { item in
                                    let s: SidebarSection = { if case .page(_, let sec) = item { return sec } else { return .activity } }()
                                    HStack {
                                        Label(s.rawValue, systemImage: s.icon)
                                        Spacer(minLength: 4)
                                        // Unfolded, the alert count sits on Activity, where the alerts are.
                                        if s == .activity, let n = model.alertCounts[agent], n > 0 {
                                            CountBadge(count: n, onSelection: model.selection == .page(agent: agent, section: s))
                                        }
                                    }
                                    .padding(.leading, 30)
                                    .tag(item)
                                }
                            }
                        }
                        if model.agents.isEmpty {
                            Text("No agents yet").foregroundStyle(.secondary)
                        }
                    }
                    List(selection: $model.selection) {
                        Label("Settings", systemImage: SidebarSection.settings.icon).tag(SidebarItem.settings)
                    }
                    .frame(height: 52)
                    .scrollDisabled(true)
                }
                .navigationSplitViewColumnWidth(min: 170, ideal: 190, max: 240)
            } detail: {
                switch model.section {
                case .activity: ActivityView()
                case .prompts: PromptsView()
                case .sessions: SessionsView()
                case .connectors: Placeholder(title: "Connectors")
                case .settings: SettingsView()
                }
            }
            .navigationTitle("Sentient")
            .navigationSubtitle("Agent Monitor · v\(model.version)")
            .tint(Theme.accent)
        } else {
            FirstRunView()
        }
    }
}

/// An agent in the sidebar: the arrow folds its screens, the rest of the row opens its Activity.
struct AgentHeader: View {
    @EnvironmentObject var model: AppModel
    let agent: String

    var body: some View {
        let single = model.agents.count == 1
        HStack(spacing: 6) {
            Image(systemName: single || model.expanded.contains(agent) ? "chevron.down" : "chevron.right")
                .font(.caption2).foregroundStyle(.secondary)
                .frame(width: 14, height: 22)
                .opacity(single ? 0 : 1)
                .contentShape(Rectangle())
                .onTapGesture { model.toggle(agent: agent) }
            AgentIcon(agent: agent, size: 22)
            Text(AgentInfo.name(agent)).fontWeight(.semibold).lineLimit(1)
            Spacer(minLength: 0)
            // Folded, the alert count sits on the agent's own row so it can't be missed.
            if !(single || model.expanded.contains(agent)), let n = model.alertCounts[agent], n > 0 { CountBadge(count: n) }
        }
        .contentShape(Rectangle())
        .onTapGesture { model.open(agent: agent) }
    }
}

/// The small count on an agent or on its Activity item: how many alerts are waiting.
struct CountBadge: View {
    let count: Int
    /// On the selected sidebar row (drawn in the accent colour) the badge flips to dark so it stays visible.
    var onSelection = false

    private static let dark = Color(red: 0.024, green: 0.133, blue: 0.165)   // pro's text-on-cyan, #06222a

    var body: some View {
        Text("\(count)").font(.caption2.weight(.bold)).monospacedDigit()
            .foregroundStyle(onSelection ? Theme.accent : Self.dark)
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(onSelection ? Self.dark : Theme.accent, in: Capsule())
    }
}

struct Placeholder: View {
    let title: String
    var body: some View {
        Text("\(title) is not built yet.").foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// What the user is told about an agent in the setup page and in Settings.
extension AgentFolder {
    var summary: String { "Shows what \(AgentInfo.name(rawValue)) did. Reads your \(folderName) folder." }

    /// The agent maker's home page, linked from "Not installed" so someone who does not have it can get it.
    /// Home pages only, not product or docs paths, because those move.
    var productPage: URL {
        URL(string: self == .claudeCode ? "https://claude.ai" : "https://openai.com")!
    }
}

/// The first screen, shown until one agent is connected.
struct FirstRunView: View {
    var body: some View { AgentsPage(firstRun: true) }
}

/// Settings: the same page, after the first screen.
struct SettingsView: View {
    var body: some View { AgentsPage(firstRun: false) }
}

/// The agents we can read, each on a card with Connect. One is enough to get in. A connected card shows how
/// reading went where the description was, so a problem (nothing read, records not recognised) is easy to see and report.
struct AgentsPage: View {
    @EnvironmentObject var model: AppModel
    let firstRun: Bool

    private static let soon = ["OpenClaw", "Claude Desktop"]
    @State private var confirmDelete: AgentFolder?

    /// Sessions saved from this agent, whether or not it is still allowed.
    private func kept(_ agent: AgentFolder) -> Int { model.statuses[agent]?.sessions ?? 0 }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                Text(firstRun ? "See what your agents are doing" : "Settings").font(.title.bold())
                Text(firstRun ? "It reads the log files your agents already keep. Nothing leaves your Mac. Allow the ones you use."
                              : "Where Sentient reads from. Allow the agents you use.")
                    .foregroundStyle(.secondary).padding(.bottom, 14)

                SectionLabel("SUPPORTED AGENTS")
                ForEach(AgentFolder.allCases) { agent in
                    HStack(spacing: 14) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(AgentInfo.name(agent.rawValue)).font(.system(size: 15, weight: .semibold))
                            description(agent)
                            // For an agent that keeps its data somewhere other than the default folder.
                            if !model.allowed.contains(agent), model.installState(agent) != .notInstalled {
                                Button("Choose a folder…") { model.chooseFolder(for: agent) }
                                    .buttonStyle(.link).font(.caption)
                            }
                            // When the agent last did anything Sentient saved. If a user moved the agent's data folder,
                            // this stops advancing, which is the clue.
                            // Only while allowed: once it is not, the saved data stops growing, and a frozen date would mislead.
                            if model.allowed.contains(agent), let last = model.statuses[agent]?.lastActivity {
                                Text("Last activity · \(stampString(last))").font(.caption).foregroundColor(.secondary)
                            }
                        }
                        Spacer(minLength: 8)
                        // At most two buttons: allowed → Don't allow; not allowed → Allow (only if the agent's folder
                        // exists here, else "Choose a folder…" for one kept elsewhere), plus Delete data if anything is saved.
                        if model.allowed.contains(agent) {
                            OutlineButton(title: "Don't allow") { model.stopAllowing(agent) }
                        } else {
                            if kept(agent) > 0 { OutlineButton(title: "Delete data") { confirmDelete = agent } }
                            switch model.installState(agent) {
                            case .notInstalled:
                                OutlineButton(title: "Locate…") { model.locateProgram(for: agent) }
                            case .installedNotUsed, .ready:
                                ConnectButton(title: "Allow") { model.allow(agent) }
                            }
                        }
                    }
                    .padding(.horizontal, 18).padding(.vertical, 16)
                    .background(Color(nsColor: .controlBackgroundColor), in: RoundedRectangle(cornerRadius: 14))
                    .overlay(RoundedRectangle(cornerRadius: 14).stroke(Color.primary.opacity(0.12), lineWidth: 1))
                }

                SectionLabel("COMING SOON").padding(.top, 18)
                LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                    ForEach(Self.soon, id: \.self) { name in
                        Text(name).font(.system(size: 15, weight: .semibold))
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, 16).padding(.vertical, 14)
                            .overlay(RoundedRectangle(cornerRadius: 14).stroke(Color.primary.opacity(0.12), lineWidth: 1))
                            .opacity(0.5)
                    }
                }

                Text("Sentient reads only an agent's session logs, nothing else in its folder. Allowed agents appear in the sidebar.")
                    .font(.caption).foregroundStyle(.secondary).padding(.top, 10)
                if model.allowed.isEmpty && AgentFolder.allCases.allSatisfy({ model.installState($0) == .notInstalled }) {
                    Text("Neither agent was found on this Mac. Once you've installed and used one, come back here and allow it.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if let e = model.lastError { Text(e).foregroundStyle(.red).font(.caption) }
            }
            .frame(maxWidth: 560)
            .padding(.horizontal, 30).padding(.vertical, 40)
            .frame(maxWidth: .infinity)
        }
        .confirmationDialog(confirmDelete.map { "Delete what Sentient saved from \(AgentInfo.name($0.rawValue))?" } ?? "",
                            isPresented: Binding(get: { confirmDelete != nil }, set: { if !$0 { confirmDelete = nil } }),
                            titleVisibility: .visible) {
            Button("Delete data", role: .destructive) { if let a = confirmDelete { model.deleteData(a) }; confirmDelete = nil }
            Button("Cancel", role: .cancel) { confirmDelete = nil }
        } message: {
            Text("This can't be undone, and the agent may already have deleted the original logs.")
        }
    }

    /// The grey line under an agent's name: what it is, or (once connected) how reading it went.
    private func description(_ agent: AgentFolder) -> Text {
        guard model.allowed.contains(agent) else {
            let n = kept(agent)
            guard n > 0 else {
                let name = AgentInfo.name(agent.rawValue)
                let line: String
                switch model.installState(agent) {
                case .notInstalled:
                    // "Not found on this Mac. Get Claude Code": the link goes to the agent's own page.
                    // "Not found", not "not installed": all we know is that we did not find the program.
                    var link = AttributedString("Get \(name)")
                    link.link = agent.productPage
                    return (Text("\(name) not found on this Mac. ").foregroundColor(.secondary) + Text(link)).font(.callout)
                case .installedNotUsed, .ready: line = "Installed · Reads its session logs."
                }
                return Text(line).font(.callout).foregroundColor(.secondary)
            }
            return Text("Not allowed · Sentient no longer reads \(AgentInfo.name(agent.rawValue))'s folder · \(n) session\(n == 1 ? "" : "s") kept")
                .font(.callout).foregroundColor(.secondary)
        }
        let s = model.statuses[agent] ?? AgentStatus(sessions: 0, unrecognised: 0)
        let allowed = Text("Allowed").foregroundColor(Theme.accent)
        var rest = " · \(AgentInfo.name(agent.rawValue))'s folder · \(s.sessions) session\(s.sessions == 1 ? "" : "s") read"
        if s.sessions == 0 {
            rest += " · no session logs found in this folder. Has \(AgentInfo.name(agent.rawValue)) been used on this Mac?"
        } else {
            rest += " · \(s.unrecognised) record\(s.unrecognised == 1 ? "" : "s") not recognised"
        }
        return (allowed + Text(rest).foregroundColor(.secondary)).font(.callout)
    }
}

/// A small grey caps heading, as on pro and Ollama's page.
struct SectionLabel: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View {
        Text(text).font(.system(size: 12, weight: .medium)).tracking(1).foregroundStyle(.secondary).padding(.bottom, 2)
    }
}

/// The white pill button on an agent's card.
struct ConnectButton: View {
    var title = "Connect"
    let action: () -> Void
    var body: some View {
        Button(action: action) {
            Text(title).font(.system(size: 14, weight: .semibold)).foregroundStyle(Color(white: 0.06))
                .padding(.horizontal, 20).padding(.vertical, 7)
                .background(Color(white: 0.95), in: Capsule())
        }
        .buttonStyle(.plain)
    }
}

/// The quieter pill beside it (Change…): same shape, outlined.
struct OutlineButton: View {
    let title: String
    let action: () -> Void
    var body: some View {
        Button(action: action) {
            Text(title).font(.system(size: 14)).padding(.horizontal, 18).padding(.vertical, 6)
                .overlay(Capsule().stroke(Color.primary.opacity(0.25), lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

// MARK: shared pieces

/// The period dropdown in the toolbar.
struct PeriodMenu: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        Menu {
            Picker("Period", selection: $model.period) {
                ForEach(Period.allCases) { Text($0.rawValue).tag($0) }
            }
            .pickerStyle(.inline)
            .labelsHidden()
        } label: {
            HStack(spacing: 8) {
                Text(model.period.rawValue)
                Image(systemName: "chevron.up.chevron.down").font(.caption2)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 4)
        }
        .menuIndicator(.hidden)
        .fixedSize()
    }
}

/// The top of the Prompts and Sessions pages: the big number and its word. The period is not repeated;
/// the dropdown in the toolbar already shows it.
struct HeaderView: View {
    let count: Int
    let noun: String

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text("\(count)").font(.system(size: 30, weight: .bold)).monospacedDigit()
            Text(noun).font(.title3).foregroundStyle(.secondary)
        }
    }
}

/// Six counts of what happened in the period, as one block with hairline dividers, like sentient pro.
struct TilesView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        let c = model.counts
        let sum: ([ActionKind]) -> Int = { kinds in kinds.reduce(0) { $0 + (c.kinds[$1] ?? 0) } }
        TileBlock(items: [
            ("files / read", "\(sum([.read]))", false),
            ("files / changed", "\(sum([.created, .updated, .moved]))", false),
            ("files / deleted", "\(sum([.removed]))", true),
            ("web / requests", "\(sum([.network]))", false),
            ("commands / run", "\(sum([.ranCommand]))", false),
            ("actions / failed", "\(c.failed)", false),
        ])
    }
}

/// pro's tile label: "files / changed", the first word brighter and medium weight, the rest dimmer.
private func tileLabel(_ s: String) -> Text {
    let parts = s.components(separatedBy: " / ")
    let head = Text(parts[0]).fontWeight(.medium).foregroundColor(.secondary)
    guard parts.count > 1 else { return head }
    return head + Text(" / \(parts[1])").foregroundColor(Color.secondary.opacity(0.7))
}

/// Up to six tiles in one block with hairline dividers: label on top, number below. A highlighted tile turns cyan when not 0.
struct TileBlock: View {
    let items: [(String, String, Bool)]

    var body: some View {
        VStack(spacing: 1) {
            ForEach(0..<2, id: \.self) { r in
                HStack(spacing: 1) {
                    ForEach(0..<3, id: \.self) { c in
                        if r * 3 + c < items.count {
                            let t = items[r * 3 + c]
                            VStack(alignment: .leading, spacing: 2) {
                                tileLabel(t.0).font(.system(size: 12, design: .monospaced)).lineLimit(1)
                                Text(t.1).font(.system(size: 26, weight: .semibold)).monospacedDigit()
                                    .foregroundStyle(t.2 && t.1 != "0" ? Theme.accent : Color.primary)
                            }
                            .padding(.horizontal, 14).padding(.vertical, 12)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color(nsColor: .controlBackgroundColor))
                        } else {
                            // no tile here: the divider colour shows through, as in pro's grid
                            Color.clear.frame(maxWidth: .infinity, maxHeight: .infinity)
                        }
                    }
                }
            }
        }
        .background(Color.primary.opacity(0.12))
        .clipShape(RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color.primary.opacity(0.12), lineWidth: 1))
    }
}

struct BarGraph: View {
    let counts: [Int]

    var body: some View {
        let top = max(counts.max() ?? 0, 1)
        HStack(alignment: .bottom, spacing: 3) {
            ForEach(counts.indices, id: \.self) { i in
                RoundedRectangle(cornerRadius: 2)
                    .fill(counts[i] > 0 ? Theme.accent : Color.secondary.opacity(0.25))
                    .frame(width: 7, height: max(4, 34 * CGFloat(counts[i]) / CGFloat(top)))
            }
        }
        .frame(height: 34, alignment: .bottom)
        .help("When things happened in this period")
    }
}

/// An agent's icon: a terminal glyph for command-line agents; desktop agents will show their app's own icon.
/// Used once, next to the agent's name in the sidebar.
struct AgentIcon: View {
    let agent: String
    let size: CGFloat

    var body: some View {
        RoundedRectangle(cornerRadius: size * 0.27)
            .fill(Color.orange.opacity(0.18))
            .frame(width: size, height: size)
            .overlay(
                Image(systemName: AgentInfo.symbol(agent))
                    .font(.system(size: size * 0.5, weight: .semibold))
                    .foregroundStyle(Color.orange)
            )
    }
}

private func kindColor(_ kind: ActionKind, failed: Bool = false) -> Color {
    if failed { return .secondary }
    switch kind {
    case .created: return .green
    case .updated: return .blue
    case .removed: return .red
    case .moved: return .purple
    case .network: return .teal
    case .connector, .appCalled: return .orange
    case .read, .sourceControl, .ranCommand, .usedTool: return .secondary
    }
}

struct KindIcon: View {
    let row: FeedRow
    var size: CGFloat = 34

    var body: some View {
        let color = kindColor(row.kind, failed: row.failed)
        Circle().fill(color.opacity(0.15)).frame(width: size, height: size)
            .overlay(Image(systemName: row.text.symbol).font(.system(size: size * 0.45)).foregroundStyle(color))
    }
}

/// A failed action is marked the way sentient pro marks it: the row's normal icon, this small tag, a thin grey bar.
struct FailedTag: View {
    var body: some View {
        Text("failed").font(.system(size: 11))
            .padding(.horizontal, 8).padding(.vertical, 2)
            .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 5))
    }
}

/// "Dec 24, 4:13 PM": the one way a time is written everywhere.
func stampString(_ ts: Date) -> String {
    "\(ts.formatted(.dateTime.month(.abbreviated).day())), \(ts.formatted(.dateTime.hour().minute()))"
}

/// A row's grey subheader with the time at its end, smaller and fainter than the rest
/// ("Invoices · Dec 24, 4:13 PM"), so the eye goes to the title first.
func subline(_ text: String?, _ ts: Date?) -> Text? {
    let stamp = Text(ts.map { stampString($0) } ?? "").font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65))
    switch (text, ts) {
    case let (t?, _?):
        return Text(t).font(.caption).foregroundColor(.secondary)
            + Text(" · ").font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65)) + stamp
    case let (t?, nil): return Text(t).font(.caption).foregroundColor(.secondary)
    case (nil, _?): return stamp
    default: return nil
    }
}

/// What a prompt or session caused, as small icon-and-count pills. Plain reads are left out.
struct ActionPills: View {
    let chips: [ActionKind: Int]
    let failed: Int

    private static let order: [ActionKind] = [.created, .updated, .moved, .removed, .network, .connector, .appCalled, .sourceControl, .ranCommand, .usedTool]

    var body: some View {
        HStack(spacing: 6) {
            ForEach(Self.order.filter { (chips[$0] ?? 0) > 0 }, id: \.self) { k in
                pill(symbol: k.symbol, count: chips[k] ?? 0, color: kindColor(k))
            }
            if failed > 0 {
                Text("\(failed) failed").font(.caption).foregroundStyle(.secondary)
                    .padding(.horizontal, 8).padding(.vertical, 2)
                    .background(.quaternary.opacity(0.6), in: Capsule())
            }
        }
    }

    private func pill(symbol: String, count: Int, color: Color) -> some View {
        HStack(spacing: 4) {
            Image(systemName: symbol).font(.system(size: 10, weight: .semibold))
            Text("\(count)").font(.caption.weight(.semibold)).monospacedDigit()
        }
        .foregroundStyle(color)
        .padding(.horizontal, 8).padding(.vertical, 2)
        .background(color.opacity(0.15), in: Capsule())
    }
}

// MARK: Activity

struct ActivityView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        HStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    if let e = model.lastError { Text(e).font(.caption).foregroundStyle(.red) }
                    if !model.alerts.isEmpty { AlertsSection(); Divider().padding(.vertical, 4) }
                    TilesView()
                    Divider().padding(.vertical, 4)
                    if model.feed.isEmpty {
                        Text(model.emptyText(noun: "activity"))
                            .foregroundStyle(.secondary).multilineTextAlignment(.center)
                            .padding(.top, 30).padding(.horizontal, 24).frame(maxWidth: .infinity)
                    }
                    rows(model.feed)
                }
                .padding(.horizontal, 24).padding(.vertical, 20)
            }
            if let alert = model.selectedAlert {
                Divider()
                AlertPanel(alert: alert).frame(width: 290)
            } else if let row = model.selected {
                Divider()
                DetailPanel(row: row).frame(width: 280)
            }
        }
        .toolbar { ToolbarItem { PeriodMenu() } }
    }

    private func rows(_ rows: [FeedRow]) -> some View {
        LazyVStack(spacing: 2) {
            ForEach(rows) { row in
                FeedRowView(row: row, selected: model.selected?.id == row.id)
                    .onTapGesture { model.selectedAlert = nil; model.selected = row }
            }
        }
    }
}

/// "Needs attention": what the agent did that the user should look at, above the feed.
struct AlertsSection: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text("NEEDS ATTENTION").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                CountBadge(count: model.alerts.count)
            }
            ForEach(model.alerts) { a in
                AlertRowView(alert: a, selected: model.selectedAlert?.id == a.id)
                    .onTapGesture { model.selected = nil; model.selectedAlert = a }
            }
        }
    }
}

/// One alert in the list: a title, the time, and a chevron. The details and Acknowledge are in the side panel.
struct AlertRowView: View {
    let alert: AlertRow
    let selected: Bool

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: "exclamationmark.triangle").font(.system(size: 16))
                .foregroundStyle(Theme.accent)
                .frame(width: 34, height: 34)
                .background(Circle().strokeBorder(Theme.accent, lineWidth: 1.5))
            VStack(alignment: .leading, spacing: 2) {
                Text(AlertText.title(alert)).font(.system(size: 14, weight: .semibold)).lineLimit(1)
                if let ts = alert.action.timestamp {
                    Text(stampString(ts)).font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65))
                }
            }
            Spacer(minLength: 8)
            Image(systemName: "chevron.right").font(.caption).foregroundStyle(.secondary)
        }
        .padding(.vertical, 12).padding(.leading, 17).padding(.trailing, 14)
        .background(Color(nsColor: .controlBackgroundColor))
        .overlay(alignment: .leading) { Rectangle().fill(Theme.accent).frame(width: 3) }   // full height, flush with the edge
        .clipShape(RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(selected ? Theme.accent : Color.secondary.opacity(0.25),
                                                                lineWidth: selected ? 2 : 1))
        .contentShape(Rectangle())
    }
}

/// The side panel for an alert: what the place is, what the user asked, the file, and Acknowledge.
struct AlertPanel: View {
    @EnvironmentObject var model: AppModel
    let alert: AlertRow

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    Image(systemName: "exclamationmark.triangle").font(.system(size: 18))
                        .foregroundStyle(Theme.accent)
                        .frame(width: 40, height: 40)
                        .background(Circle().strokeBorder(Theme.accent, lineWidth: 1.5))
                    Text(AlertText.title(alert)).font(.headline).lineLimit(3)
                    Spacer()
                    Button { model.selectedAlert = nil } label: { Image(systemName: "xmark") }.buttonStyle(.plain)
                }
                if let ts = alert.action.timestamp {
                    Text(stampString(ts)).font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65))
                }

                section("WHAT THIS IS") { Text(AlertText.about(alert)).font(.callout) }

                if let ask = alert.action.promptText {
                    section("YOUR REQUEST") {
                        Text("“\(ask)”").font(.callout).lineLimit(8)
                            .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                            .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 8))
                    }
                }

                section("FILE") {
                    Text(alert.path).font(.system(size: 11.5, design: .monospaced)).textSelection(.enabled)
                    if alert.count > 1 {
                        Text("Happened \(alert.count) times in this session.").font(.caption).foregroundStyle(.secondary)
                    }
                }

                Button("Acknowledge") { model.acknowledge(alert) }
                    .buttonStyle(.borderedProminent).padding(.top, 6)
            }
            .padding(20)
        }
    }

    private func section<C: View>(_ title: String, @ViewBuilder _ content: () -> C) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
            content()
        }
    }
}

struct FeedRowView: View {
    let row: FeedRow
    let selected: Bool

    var body: some View {
        let t = row.text
        HStack(spacing: 12) {
            KindIcon(row: row)
            VStack(alignment: .leading, spacing: 1) {
                (Text(t.verb).fontWeight(.semibold) + Text(t.detail.map { " · \($0)" } ?? "").fontWeight(.regular))
                    .lineLimit(1)
                if let l = subline(t.subtitle, row.timestamp) { l.lineLimit(1) }
            }
            Spacer(minLength: 8)
            if row.failed { FailedTag() }
        }
        .padding(.vertical, 8).padding(.horizontal, 8)
        .overlay(alignment: .leading) {
            if row.failed { RoundedRectangle(cornerRadius: 2).fill(Color.secondary.opacity(0.6)).frame(width: 3).padding(.vertical, 6) }
        }
        .background(selected ? Theme.accent.opacity(0.12) : .clear, in: RoundedRectangle(cornerRadius: 10))
        .contentShape(Rectangle())
    }
}

struct DetailPanel: View {
    @EnvironmentObject var model: AppModel
    let row: FeedRow

    private var canReveal: Bool {
        [.created, .updated, .moved].contains(row.kind) && !row.failed && (row.subject?.hasPrefix("/") ?? false)
    }

    var body: some View {
        let t = row.text
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    KindIcon(row: row, size: 40)
                    Text(t.detail ?? t.verb).font(.headline).lineLimit(2)
                    Spacer()
                    Button { model.selected = nil } label: { Image(systemName: "xmark") }.buttonStyle(.plain)
                }
                if let ts = row.timestamp {
                    Text(stampString(ts)).font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65))
                }

                if row.failed {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("WHY IT DIDN'T HAPPEN").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                        Text(row.error ?? "The log doesn't say why.")
                            .font(.callout).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }

                if let ask = row.promptText {
                    Text("“\(ask)”")
                        .font(.callout).italic().lineLimit(6)
                        .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 8))
                }

                if let path = row.subject, path.hasPrefix("/") {
                    Label(path, systemImage: "folder").font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
                }
                if let cmd = row.detail, !cmd.isEmpty {
                    DisclosureGroup("Command") {
                        Text(cmd).font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                Button {
                    if let p = row.subject { NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: p)]) }
                } label: { Label("Show in Finder", systemImage: "magnifyingglass") }
                    .disabled(!canReveal)
            }
            .padding(20)
        }
    }
}

// MARK: Prompts

struct PromptsView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        HStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    if let e = model.lastError { Text(e).font(.caption).foregroundStyle(.red) }
                    HeaderView(count: model.prompts.count, noun: model.prompts.count == 1 ? "prompt" : "prompts")
                    Divider().padding(.vertical, 4)
                    if let s = model.sessionFilter {
                        HStack(spacing: 8) {
                            Image(systemName: "rectangle.stack").foregroundStyle(.secondary)
                            Text("Session · \(s.project ?? "unknown")").font(.callout)
                            Button { model.sessionFilter = nil } label: { Image(systemName: "xmark.circle.fill") }
                                .buttonStyle(.plain).foregroundStyle(.secondary)
                        }
                        .padding(.vertical, 2)
                    }
                    if model.prompts.isEmpty {
                        Text(model.emptyText(noun: "prompts"))
                            .foregroundStyle(.secondary).multilineTextAlignment(.center)
                            .padding(.top, 30).padding(.horizontal, 24).frame(maxWidth: .infinity)
                    }
                    LazyVStack(spacing: 2) {
                        ForEach(model.prompts, id: \.id) { card in
                            PromptRowView(card: card, selected: model.selectedPrompt?.id == card.id)
                                .onTapGesture { model.selectedPrompt = card }
                        }
                    }
                }
                .padding(.horizontal, 24).padding(.vertical, 20)
            }
            if let card = model.selectedPrompt {
                Divider()
                PromptPanel(card: card).frame(width: 290)
            }
        }
        .toolbar { ToolbarItem { PeriodMenu() } }
    }
}

struct PromptRowView: View {
    let card: PromptCard
    let selected: Bool

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(card.text).font(.system(size: 14)).foregroundStyle(Color.primary.opacity(0.85)).lineLimit(2)
                if let l = subline(nil, card.timestamp) { l }
                ActionPills(chips: card.chips, failed: card.failedCount).padding(.top, 3)
            }
            Spacer(minLength: 8)
        }
        .padding(.vertical, 11).padding(.horizontal, 8)
        .background(selected ? Theme.accent.opacity(0.10) : .clear, in: RoundedRectangle(cornerRadius: 10))
        .overlay(alignment: .bottom) { if !selected { Divider() } }
        .contentShape(Rectangle())
    }
}

struct PromptPanel: View {
    @EnvironmentObject var model: AppModel
    let card: PromptCard


    var body: some View {
        let shown = model.promptActions.filter { $0.kind != .read }
        let reads = model.promptActions.filter { $0.kind == .read && !$0.failed }.count
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    Text("YOU ASKED").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                    Spacer()
                    Button { model.selectedPrompt = nil } label: { Image(systemName: "xmark") }.buttonStyle(.plain)
                }
                Text("“\(card.text)”")
                    .font(.callout).lineLimit(8)
                    .padding(10).frame(maxWidth: .infinity, alignment: .leading)
                    .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 8))
                HStack(spacing: 6) {
                    if let p = card.project { Text("\(p) ·") }
                    if let ts = card.timestamp { Text(stampString(ts)) }
                    if let ms = card.durationMs { Text("· \(Activity.duration(ms: ms))") }
                }
                .font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65))

                Text("WHAT IT DID").font(.caption.weight(.semibold)).foregroundStyle(.secondary).padding(.top, 6)
                if shown.isEmpty { Text("No action taken").font(.callout).foregroundStyle(.secondary) }
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(shown) { a in
                        HStack(spacing: 9) {
                            KindIcon(row: a, size: 26)
                            Text(a.text.detail ?? a.text.verb).font(.callout).lineLimit(1)
                            Spacer(minLength: 4)
                            if let ts = a.timestamp {
                                Text(ts, format: .dateTime.hour().minute()).font(.system(size: 11)).foregroundColor(Color.secondary.opacity(0.65))
                            }
                            if a.failed { FailedTag() }
                        }
                        .contentShape(Rectangle())
                        .onTapGesture { model.show(.activity); model.selected = a }
                    }
                }
                if reads > 0 {
                    Label("Also read \(reads) file\(reads == 1 ? "" : "s")", systemImage: "eye")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            .padding(20)
        }
    }
}

// MARK: Sessions

struct SessionsView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                if let e = model.lastError { Text(e).font(.caption).foregroundStyle(.red) }
                HeaderView(count: model.sessions.count, noun: model.sessions.count == 1 ? "session" : "sessions")
                Divider().padding(.vertical, 4)
                if model.sessions.isEmpty {
                    Text(model.emptyText(noun: "sessions"))
                        .foregroundStyle(.secondary).multilineTextAlignment(.center)
                        .padding(.top, 30).padding(.horizontal, 24).frame(maxWidth: .infinity)
                }
                LazyVStack(spacing: 2) {
                    ForEach(model.sessions, id: \.id) { s in
                        SessionRowView(session: s).onTapGesture { model.open(session: s) }
                    }
                }
            }
            .padding(.horizontal, 24).padding(.vertical, 20)
        }
        .toolbar { ToolbarItem { PeriodMenu() } }
    }
}

struct SessionRowView: View {
    let session: SessionRow

    private var subtitle: String { "\(session.promptCount) prompt\(session.promptCount == 1 ? "" : "s")" }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(session.project ?? "Unknown project").font(.system(size: 14)).foregroundStyle(Color.primary.opacity(0.85)).lineLimit(1)
                if let l = subline(subtitle, session.startedAt) { l }
                ActionPills(chips: session.chips, failed: session.failedCount).padding(.top, 3)
            }
            Spacer(minLength: 8)
        }
        .padding(.vertical, 11).padding(.horizontal, 8)
        .overlay(alignment: .bottom) { Divider() }
        .contentShape(Rectangle())
    }
}
