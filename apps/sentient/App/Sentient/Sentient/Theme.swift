import AppKit
import SwiftUI

/// The colours the app shares with sentient pro: cyan for "look at this", greys elsewhere.
/// Defined here, not taken from the system accent colour: a Mac set to Blue (not Multicolor) would paint our marks blue.
enum Theme {
    /// Cyan: #04d9ff on dark, the deeper #007e96 on light (pro's two values).
    static let accent = Color(nsColor: NSColor(name: nil) { appearance in
        if appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua {
            return NSColor(srgbRed: 0.016, green: 0.851, blue: 1.0, alpha: 1)
        }
        return NSColor(srgbRed: 0.0, green: 0.494, blue: 0.588, alpha: 1)
    })
}
