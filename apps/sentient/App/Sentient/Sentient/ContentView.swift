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
                    List(selection: $model.section) {
                        ForEach([SidebarSection.activity, .prompts, .sessions, .connectors]) { s in
                            Label(s.rawValue, systemImage: s.icon).tag(s)
                        }
                    }
                    List(selection: $model.section) {
                        Label("Settings", systemImage: SidebarSection.settings.icon).tag(SidebarSection.settings)
                    }
                    .frame(height: 52)
                    .scrollDisabled(true)
                }
                .navigationSplitViewColumnWidth(min: 150, ideal: 160, max: 200)
            } detail: {
                switch model.section ?? .activity {
                case .activity: ActivityView()
                case .prompts: PromptsView()
                case .sessions: SessionsView()
                case .connectors: Placeholder(title: "Connectors")
                case .settings: Placeholder(title: "Settings")
                }
            }
            .navigationTitle("Sentient")
            .navigationSubtitle("Agent activity · v\(model.version)")
        } else {
            FirstRunView()
        }
    }
}

struct Placeholder: View {
    let title: String
    var body: some View {
        Text("\(title) is not built yet.").foregroundStyle(.secondary).frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

struct FirstRunView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        VStack(spacing: 14) {
            Image(systemName: "eye").font(.system(size: 44)).foregroundStyle(.secondary)
            Text("See what your AI agents did").font(.title2.bold())
            Text("Sentient shows what Claude Code did as a result of your prompts.\nIt reads the log files Claude Code already keeps. Nothing leaves your Mac.")
                .multilineTextAlignment(.center).foregroundStyle(.secondary)
            Button("Choose your .claude folder…") { model.grantFolder() }
                .buttonStyle(.borderedProminent).controlSize(.large)
            if let e = model.lastError { Text(e).foregroundStyle(.red).font(.caption) }
        }
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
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

/// The big number, its words, and (for Activity) the small bar graph.
struct HeaderView: View {
    @EnvironmentObject var model: AppModel
    let count: Int
    var noun: String? = nil
    var showBars = false

    var body: some View {
        HStack(alignment: .bottom) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text("\(count)").font(.system(size: 30, weight: .bold)).monospacedDigit()
                Text([noun, model.period.headlineSuffix].compactMap { $0 }.joined(separator: " "))
                    .font(.title3).foregroundStyle(.secondary)
            }
            Spacer()
            if showBars { BarGraph(counts: model.bars) }
        }
    }
}

struct BarGraph: View {
    let counts: [Int]

    var body: some View {
        let top = max(counts.max() ?? 0, 1)
        HStack(alignment: .bottom, spacing: 3) {
            ForEach(counts.indices, id: \.self) { i in
                RoundedRectangle(cornerRadius: 2)
                    .fill(counts[i] > 0 ? Color.accentColor : Color.secondary.opacity(0.25))
                    .frame(width: 7, height: max(4, 34 * CGFloat(counts[i]) / CGFloat(top)))
            }
        }
        .frame(height: 34, alignment: .bottom)
        .help("When things happened in this period")
    }
}

struct AgentChips: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        // With one agent there is nothing to choose between, so the whole row is hidden.
        if model.agents.count > 1 {
            HStack(spacing: 8) {
                chip(selected: model.agentFilter == nil, help: "All agents") {
                    Text("All").font(.caption.bold())
                } action: { model.agentFilter = nil }
                ForEach(model.agents, id: \.self) { agent in
                    chip(selected: model.agentFilter == agent, help: AgentInfo.name(agent)) {
                        AgentIcon(agent: agent, size: 26)
                    } action: { model.agentFilter = agent }
                }
            }
        }
    }

    private func chip<Content: View>(selected: Bool, help: String, @ViewBuilder content: () -> Content, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            content()
                .frame(width: 34, height: 34)
                .background(.quaternary.opacity(0.6), in: RoundedRectangle(cornerRadius: 10))
                .overlay(RoundedRectangle(cornerRadius: 10).stroke(selected ? Color.accentColor : .clear, lineWidth: 2))
                .opacity(selected ? 1 : 0.6)
        }
        .buttonStyle(.plain)
        .help(help)
    }
}

/// An agent's icon: a terminal glyph for command-line agents; desktop agents will show their app's own icon.
/// Hidden everywhere while only one agent has activity: the icon would repeat on every row and say nothing.
struct AgentIcon: View {
    @EnvironmentObject var model: AppModel
    let agent: String
    let size: CGFloat

    var body: some View {
        if model.agents.count > 1 {
            RoundedRectangle(cornerRadius: size * 0.27)
                .fill(Color.orange.opacity(0.18))
                .frame(width: size, height: size)
                .overlay(
                    Image(systemName: AgentInfo.isCommandLine(agent) ? "terminal" : "app")
                        .font(.system(size: size * 0.5, weight: .semibold))
                        .foregroundStyle(Color.orange)
                )
                .help(AgentInfo.name(agent))
        }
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

/// Date on top, time below, the same on every row.
struct DateTimeColumn: View {
    let date: Date?

    var body: some View {
        if let ts = date {
            VStack(alignment: .trailing, spacing: 0) {
                Text(ts, format: .dateTime.month(.abbreviated).day())
                Text(ts, format: .dateTime.hour().minute()).foregroundStyle(.secondary)
            }
            .font(.caption)
            .frame(width: 90, alignment: .trailing)
        }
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
            if failed > 0 { pill(symbol: "exclamationmark.triangle", count: failed, color: .secondary) }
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
        let groups = Activity.groupByAgent(model.feed)
        let sections = model.agentFilter == nil && groups.count > 1
        HStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    if let e = model.lastError { Text(e).font(.caption).foregroundStyle(.red) }
                    HeaderView(count: model.feed.count, showBars: true)
                    AgentChips()
                    if model.feed.isEmpty {
                        Text("Nothing happened in this period.")
                            .foregroundStyle(.secondary).padding(.top, 30).frame(maxWidth: .infinity)
                    }
                    if sections {
                        ForEach(groups, id: \.agent) { g in
                            HStack(spacing: 9) {
                                AgentIcon(agent: g.agent, size: 22)
                                Text(AgentInfo.name(g.agent)).fontWeight(.semibold)
                                Text("\(g.rows.count)").foregroundStyle(.secondary)
                            }
                            .padding(.top, 14).padding(.leading, 8)
                            rows(g.rows)
                        }
                    } else {
                        rows(model.feed)
                    }
                }
                .padding(.horizontal, 24).padding(.vertical, 20)
            }
            if let row = model.selected {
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
                    .onTapGesture { model.selected = row }
            }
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
                if let s = t.subtitle { Text(s).font(.caption).foregroundStyle(.secondary).lineLimit(1) }
            }
            Spacer(minLength: 8)
            DateTimeColumn(date: row.timestamp)
        }
        .opacity(row.failed ? 0.6 : 1)
        .padding(.vertical, 8).padding(.horizontal, 8)
        .background(selected ? Color.accentColor.opacity(0.12) : .clear, in: RoundedRectangle(cornerRadius: 10))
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
                HStack(spacing: 6) {
                    if let ts = row.timestamp {
                        Text("\(ts.formatted(.dateTime.month(.abbreviated).day())) · \(ts.formatted(.dateTime.hour().minute()))")
                    }
                    AgentIcon(agent: row.agent, size: 18)
                }
                .font(.caption).foregroundStyle(.secondary)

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

                if !model.siblings.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(model.siblings) { s in
                            HStack(spacing: 8) {
                                KindIcon(row: s, size: 24)
                                Text(s.text.detail ?? s.text.verb).font(.callout).lineLimit(1)
                                    .foregroundStyle(s.failed ? .secondary : .primary)
                            }
                            .contentShape(Rectangle())
                            .onTapGesture { model.selected = s }
                        }
                    }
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
                    AgentChips()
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
                        Text("No prompts in this period.")
                            .foregroundStyle(.secondary).padding(.top, 30).frame(maxWidth: .infinity)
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

    private var subtitle: String {
        [card.project, card.durationMs.map(Activity.duration(ms:))].compactMap { $0 }.joined(separator: " · ")
    }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(card.text).fontWeight(.semibold).lineLimit(2)
                if !subtitle.isEmpty { Text(subtitle).font(.caption).foregroundStyle(.secondary) }
                ActionPills(chips: card.chips, failed: card.failedCount).padding(.top, 3)
            }
            Spacer(minLength: 8)
            DateTimeColumn(date: card.timestamp)
        }
        .padding(.vertical, 10).padding(.horizontal, 8)
        .background(selected ? Color.accentColor.opacity(0.12) : .clear, in: RoundedRectangle(cornerRadius: 10))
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
                    if let ts = card.timestamp {
                        Text("\(ts.formatted(.dateTime.month(.abbreviated).day())) · \(ts.formatted(.dateTime.hour().minute()))")
                    }
                    if let ms = card.durationMs { Text("· \(Activity.duration(ms: ms))") }
                    AgentIcon(agent: card.agent, size: 18)
                }
                .font(.caption).foregroundStyle(.secondary)

                Text("WHAT IT DID").font(.caption.weight(.semibold)).foregroundStyle(.secondary).padding(.top, 6)
                if shown.isEmpty { Text("No action taken").font(.callout).foregroundStyle(.secondary) }
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(shown) { a in
                        HStack(spacing: 9) {
                            KindIcon(row: a, size: 26)
                            Text(a.text.detail ?? a.text.verb).font(.callout).lineLimit(1)
                            Spacer(minLength: 4)
                            if let ts = a.timestamp {
                                Text(ts, format: .dateTime.hour().minute()).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .opacity(a.failed ? 0.6 : 1)
                        .contentShape(Rectangle())
                        .onTapGesture { model.section = .activity; model.selected = a }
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
                AgentChips()
                if model.sessions.isEmpty {
                    Text("No sessions in this period.")
                        .foregroundStyle(.secondary).padding(.top, 30).frame(maxWidth: .infinity)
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

    private var subtitle: String {
        let prompts = "\(session.promptCount) prompt\(session.promptCount == 1 ? "" : "s")"
        guard let a = session.startedAt, let b = session.endedAt else { return prompts }
        return "\(prompts) · \(Activity.duration(ms: Int(b.timeIntervalSince(a) * 1000)))"
    }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            AgentIcon(agent: session.agent, size: 26)
            VStack(alignment: .leading, spacing: 3) {
                Text(session.project ?? "Unknown project").fontWeight(.semibold).lineLimit(1)
                Text(subtitle).font(.caption).foregroundStyle(.secondary)
                ActionPills(chips: session.chips, failed: session.failedCount).padding(.top, 3)
            }
            Spacer(minLength: 8)
            if let a = session.startedAt {
                VStack(alignment: .trailing, spacing: 0) {
                    Text(a, format: .dateTime.month(.abbreviated).day())
                    if let b = session.endedAt {
                        Text("\(a.formatted(.dateTime.hour().minute()))–\(b.formatted(.dateTime.hour().minute()))").foregroundStyle(.secondary)
                    } else {
                        Text(a, format: .dateTime.hour().minute()).foregroundStyle(.secondary)
                    }
                }
                .font(.caption)
            }
        }
        .padding(.vertical, 10).padding(.horizontal, 8)
        .contentShape(Rectangle())
    }
}
