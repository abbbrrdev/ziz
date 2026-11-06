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

/// A screenshot for a question: smaller JPEG, plus the sizes needed to turn
/// the model's pixel coordinates back into screen points.
struct Shot {
    var jpeg: Data
    var width: Int          // image pixels
    var height: Int
    var screenWidth: CGFloat // main display points
    var screenHeight: CGFloat

    /// Image pixels → top-left screen points.
    func toScreen(x: Int, y: Int) -> CGPoint {
        CGPoint(x: CGFloat(x) * screenWidth / CGFloat(max(width, 1)), y: CGFloat(y) * screenHeight / CGFloat(max(height, 1)))
    }
}

extension Screen {
    static func captureShot(maxWidth: Int = 1280) async throws -> Shot {
        let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        let mainID = CGMainDisplayID()
        guard let display = content.displays.first(where: { $0.displayID == mainID }) ?? content.displays.first else {
            throw ServerError(message: "не нашёл экран")
        }
        let pid = ProcessInfo.processInfo.processIdentifier
        let ours = content.windows.filter { $0.owningApplication?.processID == pid }
        let filter = SCContentFilter(display: display, excludingWindows: ours)
        let cfg = SCStreamConfiguration()
        let scale = min(1, CGFloat(maxWidth) / CGFloat(display.width))
        cfg.width = Int(CGFloat(display.width) * scale)
        cfg.height = Int(CGFloat(display.height) * scale)
        cfg.showsCursor = false
        let image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg)
        let rep = NSBitmapImageRep(cgImage: image)
        guard let jpeg = rep.representation(using: .jpeg, properties: [.compressionFactor: 0.7]) else {
            throw ServerError(message: "не удалось сохранить скриншот")
        }
        return Shot(jpeg: jpeg, width: image.width, height: image.height,
                    screenWidth: CGFloat(display.width), screenHeight: CGFloat(display.height))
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
