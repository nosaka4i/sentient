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
    dependencies: [
        .package(url: "https://github.com/groue/GRDB.swift.git", from: "7.0.0"),
        // SHA-256 on Linux; on the Mac CryptoKit is used.
        .package(url: "https://github.com/apple/swift-crypto.git", from: "3.0.0"),
    ],
    targets: [
        .target(
            name: "SentientCore",
            dependencies: [
                .product(name: "GRDB", package: "GRDB.swift"),
                .product(name: "Crypto", package: "swift-crypto", condition: .when(platforms: [.linux])),
            ]
        ),
        .testTarget(name: "SentientCoreTests", dependencies: ["SentientCore"]),
    ],
    swiftLanguageModes: [.v5]
)
