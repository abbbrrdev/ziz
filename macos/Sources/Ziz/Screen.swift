import AppKit
import AVFoundation
import ScreenCaptureKit
import Speech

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

enum Screen {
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

/// All four permissions Ziz needs (задача 46 п.7) and how to check, request
/// and route to each one. Mic/speech show a real system alert the first
/// time (requestAccess/requestAuthorization wait for the person's answer);
/// Accessibility and Screen Recording never show a "Разрешить" alert —
/// macOS only opens System Settings, so the only way to find out they were
/// granted is to keep checking (see PermissionsScreen's polling).
enum Permissions {
    enum Status { case granted, denied, notDetermined }

    /// One permission's current status, with the System Settings pane that
    /// grants it (задача 45 п.1 wants a button straight to the pane).
    struct Item { var name: String; var paneURL: URL; var status: Status }

    static var microphone: Status {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return .granted
        case .notDetermined: return .notDetermined
        default: return .denied
        }
    }

    static var speech: Status {
        switch SFSpeechRecognizer.authorizationStatus() {
        case .authorized: return .granted
        case .notDetermined: return .notDetermined
        default: return .denied
        }
    }

    // AX/Screen Recording have no public "denied vs never asked" distinction
    // (AXIsProcessTrusted/CGPreflightScreenCaptureAccess are just true/false) —
    // treat anything but granted as notDetermined so the UI always offers
    // "Открыть Настройки" for these two, which is the only way forward either way.
    static var accessibility: Status { AXIsProcessTrusted() ? .granted : .notDetermined }
    static var screenRecording: Status { CGPreflightScreenCaptureAccess() ? .granted : .notDetermined }

    static var allItems: [Item] {
        [
            Item(name: "Микрофон", paneURL: pane("Privacy_Microphone"), status: microphone),
            Item(name: "Распознавание речи", paneURL: pane("Privacy_SpeechRecognition"), status: speech),
            Item(name: "Универсальный доступ", paneURL: pane("Privacy_Accessibility"), status: accessibility),
            Item(name: "Запись экрана", paneURL: pane("Privacy_ScreenCapture"), status: screenRecording),
        ]
    }

    private static func pane(_ anchor: String) -> URL {
        URL(string: "x-apple.systempreferences:com.apple.preference.security?\(anchor)")!
    }

    static var missingItems: [Item] { allItems.filter { $0.status != .granted } }
    static var missing: [String] { missingItems.map(\.name) }

    static func open(_ item: Item) { NSWorkspace.shared.open(item.paneURL) }

    // MARK: sequential requests (задача 46 п.7) — PermissionsScreen awaits
    // each of these in order, one "Дать доступ" tap at a time.

    static func requestMicrophone() async -> Bool { await AVCaptureDevice.requestAccess(for: .audio) }

    static func requestSpeech() async -> Bool {
        await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0 == .authorized) }
        }
    }

    static func requestAccessibility() {
        let key = kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String
        _ = AXIsProcessTrustedWithOptions([key: true] as CFDictionary)
    }

    static func requestScreenRecording() {
        if !CGPreflightScreenCaptureAccess() { CGRequestScreenCaptureAccess() }
    }

    /// The pre-задача-46 combined call — still used by code paths that just
    /// want to nudge AX/Screen Recording without the full sequential screen.
    static func request() {
        requestAccessibility()
        requestScreenRecording()
    }

    /// CGPreflightScreenCaptureAccess() is cached at launch and doesn't
    /// update until Ziz restarts, even after the person grants Screen
    /// Recording in Settings while it's still running. ScreenCaptureKit's
    /// own check isn't gated the same way, so a cheap, harmless content
    /// enumeration tells us "actually granted now" independent of the
    /// stale flag — the signal задача 46 wants for showing "Перезапустить
    /// Ziz" instead of leaving the person stuck on a checkbox that won't tick.
    static func probeScreenRecordingGranted() async -> Bool {
        (try? await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)) != nil
    }
}
