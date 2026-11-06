// swift-tools-version:5.9
// Ziz для Mac: иконка в меню-баре, ⌥Space — сказать или написать задачу,
// панель-остров у выреза экрана, Ziz сам работает мышью и клавиатурой.
// Сборка: macos/build.sh → macos/build/Ziz.app. Открыть в Xcode: open macos/Package.swift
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
                .linkedFramework("Security"),
            ]
        )
    ],
    swiftLanguageVersions: [.v5]
)
