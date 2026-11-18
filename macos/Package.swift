// swift-tools-version:5.9
// Ziz для Mac: иконка в меню-баре, удерживать ⌃⌥ — сказать, ⌥Space — сказать или написать,
// панель-остров у выреза экрана, Ziz сам работает мышью и клавиатурой.
// Обычно: make macos → проект Xcode (XcodeGen) → ⌘R. Без Xcode: macos/build.sh app
import PackageDescription

let package = Package(
    name: "Ziz",
    platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(
            name: "Ziz",
            path: "Sources/Ziz",
            linkerSettings: [
                .linkedFramework("AppKit"),
                .linkedFramework("SwiftUI"),
                .linkedFramework("ScreenCaptureKit"),
                .linkedFramework("Carbon"),
                .linkedFramework("AVFoundation"),
                .linkedFramework("Speech"),
                .linkedFramework("Security"),
            ]
        ),
        // Pure-function tests only (задача 45) — island geometry, binary search
        // order — nothing that touches AppKit/the network. `swift test`.
        .testTarget(name: "ZizTests", dependencies: ["Ziz"], path: "Tests/ZizTests")
    ],
    swiftLanguageVersions: [.v5]
)
