import AppKit
import Combine
import Foundation
import SentientCore
import SwiftUI

enum SidebarSection: String, CaseIterable, Identifiable {
    case activity = "Activity", connectors = "Connectors", settings = "Settings"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .activity: return "list.bullet"
        case .connectors: return "puzzlepiece.extension"
        case .settings: return "gearshape"
        }
    }
}

struct ContentView: View {
    @EnvironmentObject var model: AppModel
    @State private var section: SidebarSection? = .activity

    var body: some View {
        if model.hasFolder {
            NavigationSplitView {
                VStack(spacing: 0) {
                    List(selection: $section) {
                        Label("Activity", systemImage: SidebarSection.activity.icon).tag(SidebarSection.activity)
                        Label("Connectors", systemImage: SidebarSection.connectors.icon).tag(SidebarSection.connectors)
                    }
                    List(selection: $section) {
                        Label("Settings", systemImage: SidebarSection.settings.icon).tag(SidebarSection.settings)
                    }
                    .frame(height: 52)
                    .scrollDisabled(true)
                }
                .navigationSplitViewColumnWidth(min: 150, ideal: 160, max: 200)
            } detail: {
                switch section ?? .activity {
                case .activity: ActivityView()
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

// MARK: activity feed

struct ActivityView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        HStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let e = model.lastError { Text(e).font(.caption).foregroundStyle(.red) }
                    HeaderView()
                    AgentChips()
                    if model.feed.isEmpty {
                        Text("Nothing happened in this period.")
                            .foregroundStyle(.secondary).padding(.top, 30).frame(maxWidth: .infinity)
                    }
                    LazyVStack(spacing: 0) {
                        ForEach(model.feed) { row in
                            FeedRowView(row: row, selected: model.selected?.id == row.id)
                                .onTapGesture { model.selected = row }
                            Divider()
                        }
                    }
                }
                .padding(.horizontal, 24).padding(.vertical, 20)
            }
            if let row = model.selected {
                Divider()
                DetailPanel(row: row).frame(width: 280)
            }
        }
        .toolbar {
            ToolbarItem {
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
    }
}

struct HeaderView: View {
    @EnvironmentObject var model: AppModel

    var body: some View {
        HStack(alignment: .bottom) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text("\(model.feed.count)").font(.system(size: 30, weight: .bold)).monospacedDigit()
                Text(model.period.headlineSuffix).font(.title3).foregroundStyle(.secondary)
            }
            Spacer()
            BarGraph(counts: model.bars)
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
struct AgentIcon: View {
    let agent: String
    let size: CGFloat

    var body: some View {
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

private func kindColor(_ row: FeedRow) -> Color {
    if row.failed { return .secondary }
    switch row.kind {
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
        Circle().fill(kindColor(row).opacity(0.15)).frame(width: size, height: size)
            .overlay(Image(systemName: row.text.symbol).font(.system(size: size * 0.45)).foregroundStyle(kindColor(row)))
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
            AgentIcon(agent: row.agent, size: 20)
            if let ts = row.timestamp {
                VStack(alignment: .trailing, spacing: 0) {
                    Text(ts, format: .dateTime.month(.abbreviated).day())
                    Text(ts, format: .dateTime.hour().minute()).foregroundStyle(.secondary)
                }
                .font(.caption)
                .frame(width: 70, alignment: .trailing)
            }
        }
        .opacity(row.failed ? 0.6 : 1)
        .padding(.vertical, 9).padding(.horizontal, 8)
        .background(selected ? Color.accentColor.opacity(0.12) : .clear, in: RoundedRectangle(cornerRadius: 10))
        .contentShape(Rectangle())
    }
}

// MARK: side panel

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
