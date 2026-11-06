import AppKit
import ScreenCaptureKit

/// Screenshots of the main display in points (so the model's coordinates are
/// CGEvent coordinates), without Ziz's own overlay. Needs Screen Recording.
enum Screen {
    static func capturePNG() async throws -> Data {
        let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        let mainID = CGMainDisplayID()
        guard let display = content.displays.first(where: { $0.displayID == mainID }) ?? content.displays.first else {
            throw ServerError(message: "не нашёл экран")
        }
        let pid = ProcessInfo.processInfo.processIdentifier
        let ours = content.windows.filter { $0.owningApplication?.processID == pid }
        let filter = SCContentFilter(display: display, excludingWindows: ours)
        let cfg = SCStreamConfiguration()
        cfg.width = display.width // points, not pixels
        cfg.height = display.height
        cfg.showsCursor = true
        let image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg)
        let rep = NSBitmapImageRep(cgImage: image)
        guard let png = rep.representation(using: .png, properties: [:]) else {
            throw ServerError(message: "не удалось сохранить скриншот")
        }
        return png
    }
}

enum Permissions {
    /// Asks macOS for Accessibility (mouse/keyboard) and Screen Recording.
    static func request() {
        let key = kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String
        _ = AXIsProcessTrustedWithOptions([key: true] as CFDictionary)
        if !CGPreflightScreenCaptureAccess() {
            CGRequestScreenCaptureAccess()
        }
    }

    static var missing: [String] {
        var out: [String] = []
        if !AXIsProcessTrusted() { out.append("Универсальный доступ") }
        if !CGPreflightScreenCaptureAccess() { out.append("Запись экрана") }
        return out
    }
}
