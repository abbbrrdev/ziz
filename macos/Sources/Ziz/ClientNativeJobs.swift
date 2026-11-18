import AppKit
import Carbon.HIToolbox

// paste / open_url (задача "desktop ux round 2" п.4/7): two Job kinds the
// server's AgentDesktopRunner sends for things agent-desktop itself can't
// do reliably — pasting a long ready text instead of typing it character
// by character (unreliable for long paragraphs, and some editors draw the
// document on a canvas with no normal text field — e.g. Google Docs), and
// opening a web address with the system's default browser instead of
// typing into an address bar (set-value doesn't focus the field, and type
// needs a reliable Enter afterward). Neither goes through the agent-desktop
// subprocess — AgentDesktop.swift only runs Job.kind == "desk".

/// Inserts text via the clipboard — ⌘V — then restores whatever was there
/// before. Pastes into whatever currently has keyboard focus: unlike the
/// quick-ask write_text path (PushToTalk.swift's TextInserter), a desk task
/// has already brought the right app/field forward itself (launch, click),
/// so there's no separate "app to activate" here.
enum ClipboardPaste {
    static func run(job: Job) async -> JobResult {
        guard let text = job.paste, !text.isEmpty else {
            return JobResult(id: job.id, ok: false, error: "сервер не передал текст для вставки")
        }
        let pb = NSPasteboard.general
        let previous = pb.string(forType: .string)
        pb.clearContents()
        pb.setString(text, forType: .string)
        try? await Task.sleep(nanoseconds: 150_000_000)
        let src = CGEventSource(stateID: .combinedSessionState)
        let v = CGKeyCode(kVK_ANSI_V)
        let down = CGEvent(keyboardEventSource: src, virtualKey: v, keyDown: true)
        down?.flags = .maskCommand
        let up = CGEvent(keyboardEventSource: src, virtualKey: v, keyDown: false)
        up?.flags = .maskCommand
        down?.post(tap: .cghidEventTap)
        up?.post(tap: .cghidEventTap)
        try? await Task.sleep(nanoseconds: 400_000_000)
        if let previous {
            pb.clearContents()
            pb.setString(previous, forType: .string)
        }
        return JobResult(id: job.id, ok: true, error: nil)
    }
}

/// Opens a web address with NSWorkspace — the system's default browser,
/// whatever that is, with the person's own logins — instead of typing it
/// into some browser's address bar.
enum URLOpener {
    static func run(job: Job) -> JobResult {
        guard let raw = job.url, let url = URL(string: raw),
              let scheme = url.scheme?.lowercased(), scheme.hasPrefix("http") else {
            return JobResult(id: job.id, ok: false, error: "нужен полный http(s)-адрес")
        }
        let ok = NSWorkspace.shared.open(url)
        return JobResult(id: job.id, ok: ok, error: ok ? nil : "не удалось открыть адрес")
    }
}
