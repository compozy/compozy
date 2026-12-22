// swift-tools-version:5.9
// iOS interop harness: IT-031, and the notification text (PushEnvelope.swift of the app). CI copies build/ios/Mobilebridge.xcframework here before `xcodebuild test`.
import PackageDescription

let package = Package(
    name: "MobilebridgeInterop",
    platforms: [.iOS("17.4")],
    products: [
        .library(name: "MobilebridgeInterop", targets: ["MobilebridgeInterop"]),
    ],
    targets: [
        .binaryTarget(name: "Mobilebridge", path: "Mobilebridge.xcframework"),
        .target(
            name: "MobilebridgeInterop",
            dependencies: ["Mobilebridge"],
            // The Go net package calls libresolv, and the static framework does not link it.
            linkerSettings: [.linkedLibrary("resolv")]
        ),
        .testTarget(
            name: "MobilebridgeInteropTests",
            dependencies: ["MobilebridgeInterop", "Mobilebridge"],
            resources: [.copy("push-envelope.json")]
        ),
    ]
)
