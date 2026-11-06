import AppKit
import Carbon.HIToolbox

/// Push-to-talk: hold Control+Option anywhere, talk, release — like a walkie-talkie.
/// Pressing any other key while holding (a real ⌃⌥ shortcut) cancels it.
/// Watching keys in other apps needs the Accessibility permission.
@MainActor
final class PushToTalk {
    enum Event { case pressed, released, cancelled }
    var onEvent: ((Event) -> Void)?

    private var monitors: [Any] = []
    private var active = false
    private var pressedAt = Date()

    func start() {
        let flags: (NSEvent) -> Void = { [weak self] e in self?.flagsChanged(e) }
        let keys: (NSEvent) -> Void = { [weak self] e in self?.keyDown(e) }
        if let m = NSEvent.addGlobalMonitorForEvents(matching: .flagsChanged, handler: { e in Task { @MainActor in flags(e) } }) {
            monitors.append(m)
        }
        if let m = NSEvent.addGlobalMonitorForEvents(matching: .keyDown, handler: { e in Task { @MainActor in keys(e) } }) {
            monitors.append(m)
        }
        if let m = NSEvent.addLocalMonitorForEvents(matching: .flagsChanged, handler: { e in flags(e); return e }) {
            monitors.append(m)
        }
    }

    private func flagsChanged(_ e: NSEvent) {
        let f = e.modifierFlags.intersection(.deviceIndependentFlagsMask)
        let both = f.contains(.control) && f.contains(.option) && !f.contains(.command) && !f.contains(.shift)
        if both && !active {
            active = true
            pressedAt = Date()
            onEvent?(.pressed)
        } else if !both && active {
            active = false
            // a tap shorter than 0.3 s is a slip, not a request
            onEvent?(Date().timeIntervalSince(pressedAt) < 0.3 ? .cancelled : .released)
        }
    }

    private func keyDown(_ e: NSEvent) {
        guard active else { return }
        active = false
        onEvent?(.cancelled) // ⌃⌥ + a key is someone's shortcut, not push-to-talk
    }
}

/// Pastes text where the cursor is in the app that was in front:
/// clipboard + ⌘V, then the old clipboard comes back.
@MainActor
enum TextInserter {
    static func insert(_ text: String, into app: NSRunningApplication?) {
        guard !text.isEmpty else { return }
        if let app, app != NSRunningApplication.current {
            app.activate()
        }
        let pb = NSPasteboard.general
        let previous = pb.string(forType: .string)
        pb.clearContents()
        pb.setString(text, forType: .string)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
            let src = CGEventSource(stateID: .combinedSessionState)
            let v = CGKeyCode(kVK_ANSI_V)
            let down = CGEvent(keyboardEventSource: src, virtualKey: v, keyDown: true)
            down?.flags = .maskCommand
            let up = CGEvent(keyboardEventSource: src, virtualKey: v, keyDown: false)
            up?.flags = .maskCommand
            down?.post(tap: .cghidEventTap)
            up?.post(tap: .cghidEventTap)
            if let previous {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) {
                    pb.clearContents()
                    pb.setString(previous, forType: .string)
                }
            }
        }
    }
}
