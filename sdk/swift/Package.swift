// swift-tools-version:5.9
import PackageDescription

// CDP iOS SDK. Add via SPM: .package(url: "…/cdp-swift", from: "0.1.0").
let package = Package(
    name: "CDP",
    platforms: [.iOS(.v13), .macOS(.v11)],
    products: [.library(name: "CDP", targets: ["CDP"])],
    targets: [.target(name: "CDP", path: "Sources/CDP")]
)
