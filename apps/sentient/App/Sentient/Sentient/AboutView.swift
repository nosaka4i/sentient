import AppKit
import SwiftUI

/// Where the About panel's links go. Spec: mock about-03.
enum AboutLinks {
    static let website = URL(string: "https://nosaka.ai")!
    static let privacy = URL(string: "https://nosaka.ai/privacy")!
    static let contact = URL(string: "mailto:support@nosaka.ai")!
}

/// The About window: icon, name, "Agent Monitor", version (build), four links, copyright.
struct AboutView: View {
    @Environment(\.openWindow) private var openWindow

    private var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.5.0"
    }

    /// The build number, shown in brackets. It is not the version.
    private var build: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "1"
    }

    var body: some View {
        VStack(spacing: 0) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 84, height: 84)
            Text("Sentient")
                .font(.title2.bold())
                .padding(.top, 10)
            Text("Agent Monitor")
                .foregroundStyle(.secondary)
                .padding(.top, 2)
            Text("Version \(version) (\(build))")
                .font(.caption)
                .foregroundStyle(.tertiary)
                .padding(.top, 10)

            VStack(spacing: 6) {
                Link("https://nosaka.ai", destination: AboutLinks.website)
                Link("Privacy Policy", destination: AboutLinks.privacy)
                Link("Contact: support@nosaka.ai", destination: AboutLinks.contact)
                Button("Licences") { openWindow(id: "licences") }
                    .buttonStyle(.link)
            }
            .font(.callout)
            .tint(Theme.accent)
            .padding(.top, 14)

            Text("© 2027 nosaka.ai")
                .font(.caption2)
                .foregroundStyle(.tertiary)
                .padding(.top, 16)
        }
        .padding(.vertical, 22)
        .frame(width: 300)
    }
}

/// The Licences window: the notices the open-source licences ask us to show.
/// Only software that is inside the Mac app is listed. swift-crypto (and its swift-asn1) are in the
/// Core package for Linux only; on the Mac, Apple's own CryptoKit does the hashing, so they are not shipped.
struct LicencesView: View {
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                ForEach(LicenceText.all) { notice in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(notice.title).font(.headline)
                        Text(notice.text)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .frame(minWidth: 460, minHeight: 360)
    }
}

struct LicenceNotice: Identifiable {
    let title: String
    let text: String
    var id: String { title }
}

enum LicenceText {
    static let all: [LicenceNotice] = [
        LicenceNotice(title: "Sentient · MIT", text: """
            Copyright (c) 2026 nosaka.ai. Source code at github.com/nosaka4i/sentient.

            \(mit)
            """),
        LicenceNotice(title: "GRDB.swift · MIT", text: """
            Copyright (C) 2015-2025 Gwendal Roué

            \(mit)
            """),
    ]

    /// The MIT permission notice and disclaimer, as published with both projects.
    static let mit = """
        Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files (the "Software"), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions:

        The above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.

        THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
        """
}
