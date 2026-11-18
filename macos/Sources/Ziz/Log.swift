import Foundation
import os

// Задача 46: "что думает и делает" агент на компьютере, readable live in
// Xcode's console (⌘R) or in Terminal:
//   log stream --level debug --style compact --predicate 'subsystem == "kz.ziz.mac"'
// — see docs/architecture/desktop.md for the full cheat sheet, including the
// server-side journalctl one-liner. Задача "desktop ux round 3" п.4: every
// task/step/result/confirm line in the "agent" category is `.notice` (shown
// in `log stream` even WITHOUT --level — macOS hides .info/.debug by
// default), so --level debug above is only needed for the rare verbose
// line that doesn't warrant always-on visibility; there are none yet.
enum Log {
    static let agent = Logger(subsystem: "kz.ziz.mac", category: "agent")
    static let net = Logger(subsystem: "kz.ziz.mac", category: "net")
    static let ui = Logger(subsystem: "kz.ziz.mac", category: "ui")
}

/// This is our own debug tooling, not a third-party crash log — real text
/// (thoughts, status lines, server text) is logged with privacy: .public so
/// it's readable without `sudo log` or a debug profile. The one exception is
/// anything the person typed, said, or that gets pasted/typed on their
/// behalf (a server `stdin`/`paste` payload) — that can be anything,
/// including a password a dangerous-field confirm let through, so it's
/// logged as a length only, matching the server's own redaction.
func redactedLength(_ s: String?) -> String {
    guard let s, !s.isEmpty else { return "" }
    return "[скрыто, \(s.count) симв.]"
}

/// Reads just `ok`/`error.code` out of a desk job's raw agent-desktop
/// envelope, for logging — this client otherwise never parses the envelope
/// (задача 44), so `result.ok` alone only means "the subprocess ran",
/// not "the command it ran succeeded".
func envelopeStatus(_ envelope: String?) -> (ok: Bool, code: String?) {
    guard let envelope, let data = envelope.data(using: .utf8),
          let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
        return (true, nil)
    }
    let ok = obj["ok"] as? Bool ?? true
    let code = (obj["error"] as? [String: Any])?["code"] as? String
    return (ok, code)
}
