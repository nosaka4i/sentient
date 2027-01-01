import Combine
import SwiftUI

@main
struct SentientApp: App {
    @StateObject private var model = AppModel()
    @Environment(\.openWindow) private var openWindow

    var body: some Scene {
        WindowGroup("Sentient") {
            ContentView()
                .environmentObject(model)
                .frame(minWidth: 820, minHeight: 560)
        }
        .commands {
            // Replace the standard About box with our own (name, version, links, licences).
            CommandGroup(replacing: .appInfo) {
                Button("About Sentient") { openWindow(id: "about") }
            }
        }

        Window("About Sentient", id: "about") {
            AboutView()
        }
        .windowResizability(.contentSize)

        Window("Licences", id: "licences") {
            LicencesView()
        }
        .defaultSize(width: 480, height: 460)
    }
}
