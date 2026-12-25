import Combine
import Foundation
import SentientCore
import SwiftUI

enum SidebarSection: String, CaseIterable, Identifiable {
    case summary = "Summary", agents = "Agents", connectors = "Connectors"
    var id: String { rawValue }
    var icon: String {
        switch self {
        case .summary: return "square.grid.2x2"
        case .agents: return "person.2"
        case .connectors: return "puzzlepiece.extension"
        }
    }
}

struct ContentView: View {
    @EnvironmentObject var model: AppModel
    @State private var section: SidebarSection? = .summary

    var body: some View {
        if model.hasFolder {
            NavigationSplitView {
                List(SidebarSection.allCases, selection: $section) { s in
                    Label(s.rawValue, systemImage: s.icon).tag(s)
                }
                .navigationSplitViewColumnWidth(min: 160, ideal: 180)
            } detail: {
                switch section ?? .summary {
                case .summary: SummaryView()
                case .agents: Placeholder(title: "Agents")
                case .connectors: Placeholder(title: "Connectors")
                }
            }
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

/// Fixed tile set, in this order. Zeros stay visible but muted.
private let tileSpec: [(kind: ActionKind, label: String, icon: String)] = [
    (.read, "Files read", "doc.text"),
    (.created, "Files created", "doc.badge.plus"),
    (.updated, "Files changed", "pencil"),
    (.removed, "Files removed", "trash"),
    (.network, "Internet requests", "globe"),
    (.appCalled, "Apps opened", "app.badge"),
    (.connector, "Connector actions", "puzzlepiece.extension"),
    (.sourceControl, "Source control", "arrow.triangle.branch"),
]

struct SummaryView: View {
    @EnvironmentObject var model: AppModel

    private var statusLine: String {
        let latest = model.latestPromptDate.map { $0.formatted(date: .abbreviated, time: .shortened) } ?? "none"
        return "\(model.logFileCount) log files found · latest prompt: \(latest)"
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 20) {
                Text("Last 24 hours").font(.title2.bold())
                Text(statusLine).font(.caption).foregroundStyle(.secondary)
                if let e = model.lastError { Text(e).font(.caption).foregroundStyle(.red) }

                LazyVGrid(columns: [GridItem(.adaptive(minimum: 150), spacing: 12)], spacing: 12) {
                    ForEach(tileSpec, id: \.kind) { t in
                        let n = model.tiles[t.kind] ?? 0
                        VStack(alignment: .leading, spacing: 4) {
                            Image(systemName: t.icon).foregroundStyle(.secondary)
                            Text("\(n)").font(.system(size: 28, weight: .semibold)).monospacedDigit()
                            Text(t.label).font(.callout).foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 10))
                        .opacity(n == 0 ? 0.45 : 1)
                    }
                }

                Text("Prompts").font(.headline)
                if model.prompts.isEmpty {
                    Text("No prompts in the last 24 hours.").foregroundStyle(.secondary)
                }
                ForEach(model.prompts, id: \.id) { PromptRow(card: $0) }
            }
            .padding(24)
        }
    }
}

struct PromptRow: View {
    let card: PromptCard

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(card.timestamp.map { $0.formatted(date: .abbreviated, time: .shortened) } ?? "")
                    .font(.caption).foregroundStyle(.secondary)
                if let p = card.project { Text(p).font(.caption).foregroundStyle(.secondary) }
                Spacer()
                if let ms = card.durationMs { Text(duration(ms)).font(.caption).foregroundStyle(.secondary) }
            }
            Text(card.text).lineLimit(3)
            HStack(spacing: 6) {
                ForEach(tileSpec.filter { (card.chips[$0.kind] ?? 0) > 0 }, id: \.kind) { t in
                    Text("\(card.chips[t.kind] ?? 0) \(t.label.lowercased())")
                        .font(.caption).padding(.horizontal, 8).padding(.vertical, 3)
                        .background(.quaternary, in: Capsule())
                }
                if card.failedCount > 0 {
                    Text("\(card.failedCount) failed").font(.caption).foregroundStyle(.orange)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.quaternary.opacity(0.35), in: RoundedRectangle(cornerRadius: 10))
    }

    private func duration(_ ms: Int) -> String {
        let s = ms / 1000
        return s >= 60 ? "\(s / 60)m \(s % 60)s" : "\(s)s"
    }
}
