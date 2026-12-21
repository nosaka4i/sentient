// swift-tools-version:6.0
import PackageDescription

// The engine of the sentient app: reads agent logs, maps them to plain actions,
// stores them. No UI, so it builds and tests on Linux as well as on the Mac.
let package = Package(
    name: "SentientCore",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "SentientCore", targets: ["SentientCore"]),
    ],
    targets: [
        .target(name: "SentientCore"),
        .testTarget(name: "SentientCoreTests", dependencies: ["SentientCore"]),
    ],
    swiftLanguageModes: [.v5]
)
