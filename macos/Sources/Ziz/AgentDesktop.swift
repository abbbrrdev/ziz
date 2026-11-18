import Foundation

// Задача 44/45: runs agent-desktop (https://github.com/vercel-labs/agent-desktop,
// Apache-2.0) as a subprocess for every "desk" job and returns its JSON
// envelope to the server exactly as printed — this client never parses it,
// so a protocol change on agent-desktop's side never needs a client update.
// This is the only engine left for a real computer (задача 45 removed the
// old screenshot/CGEvent engine without a fallback); a build without the
// binary embedded (see build.sh/Makefile) just means cachedVersion() stays
// empty and the server answers with "обновите Ziz" instead of trying.

enum AgentDesktopError: Error, LocalizedError {
    case notFound
    case message(String)
    var errorDescription: String? {
        switch self {
        case .notFound: return "agent-desktop не найден на этом компьютере"
        case .message(let m): return m
        }
    }
}

struct AgentDesktop {
    /// Runs one "desk" job: `agent-desktop <command> <args...>`, piping
    /// stdin when the server sent sensitive text (type/set-value) — never
    /// passed as a process argument, where any local process (`ps`) could
    /// read it.
    static func run(job: Job) async throws -> JobResult {
        guard let command = job.command, !command.isEmpty else {
            throw AgentDesktopError.message("сервер не передал команду agent-desktop")
        }
        guard let bin = binaryPath() else { throw AgentDesktopError.notFound }
        let (stdout, _) = try await exec(bin, [command] + (job.args ?? []), stdin: job.stdin)
        return JobResult(id: job.id, ok: true, error: nil, envelope: stdout)
    }

    /// The version to report on every poll (empty = "no agent-desktop" — the
    /// server then refuses computer-control tasks for this device with a
    /// friendly "обновите Ziz" instead of trying to drive it). Checked once
    /// per launch; agent-desktop only changes with an app update, which
    /// restarts the process anyway.
    private static var cached: String??
    static func cachedVersion() -> String {
        if let cached { return cached ?? "" }
        let v = detectVersion()
        cached = v
        return v ?? ""
    }

    private static func detectVersion() -> String? {
        guard let bin = binaryPath() else { return nil }
        guard let (out, status) = try? runSync(bin, ["--version"]), status == 0 else { return nil }
        let v = out.trimmingCharacters(in: .whitespacesAndNewlines)
        return v.isEmpty ? nil : v
    }

    /// agent-desktop's own permission check (задача 45 п.1 — "проверка через
    /// agent-desktop permissions"), shown alongside our own Accessibility/
    /// Screen Recording check on first run (see Permissions.missing):
    /// raw, trimmed stdout for display, nil only when the binary itself is
    /// missing or wouldn't run at all.
    static func permissionsReport() -> String? {
        guard let bin = binaryPath() else { return nil }
        guard let (out, _) = try? runSync(bin, ["permissions"]) else { return nil }
        let text = out.trimmingCharacters(in: .whitespacesAndNewlines)
        return text.isEmpty ? nil : text
    }

    /// Bundled binary first (задача 45 — ships inside the app, see build.sh),
    /// then common install locations, then PATH — for development machines
    /// that have it from npm/brew but no bundled build yet.
    ///
    /// The bundled copy lives in Contents/Helpers, not Contents/Resources —
    /// Resources is for data, not executables, and (задача 45) a loose
    /// executable there isn't the usual place codesign/Gatekeeper expect it,
    /// which is part of why a revoked-certificate build once got quarantined
    /// as malware. Bundle.main.url(forResource:) only ever looks in
    /// Resources, so this is a plain path join instead.
    private static func binaryPath() -> String? {
        let bundled = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/agent-desktop").path
        return pickBinaryPath(
            bundled: bundled,
            searchPaths: ["/opt/homebrew/bin", "/usr/local/bin", NSHomeDirectory() + "/.npm-global/bin"],
            pathEnv: ProcessInfo.processInfo.environment["PATH"],
            isExecutable: { FileManager.default.isExecutableFile(atPath: $0) }
        )
    }

    /// Pure search order, factored out of binaryPath() so it's unit-testable
    /// without touching the real filesystem or app bundle.
    static func pickBinaryPath(bundled: String?, searchPaths: [String], pathEnv: String?, isExecutable: (String) -> Bool) -> String? {
        if let bundled, isExecutable(bundled) { return bundled }
        for base in searchPaths {
            let p = base + "/agent-desktop"
            if isExecutable(p) { return p }
        }
        for dir in (pathEnv ?? "").split(separator: ":") where !dir.isEmpty {
            let p = String(dir) + "/agent-desktop"
            if isExecutable(p) { return p }
        }
        return nil
    }

    /// Runs a short-lived agent-desktop invocation to completion and returns
    /// (stdout, exit code) — used for --version/permissions, not the "desk" jobs.
    private static func runSync(_ path: String, _ args: [String]) throws -> (String, Int32) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: path)
        p.arguments = args
        let out = Pipe()
        p.standardOutput = out
        p.standardError = Pipe()
        try p.run()
        p.waitUntilExit()
        let text = String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
        return (text, p.terminationStatus)
    }

    /// Unlike CodeAgentRunner.run, a non-zero exit code is not thrown as an
    /// error: agent-desktop's own JSON envelope (ok:false, error.code) is
    /// the actual result the server's runner expects to parse, printed to
    /// stdout regardless of exit status.
    @discardableResult
    private static func exec(_ path: String, _ args: [String], stdin: String?) async throws -> (String, Int32) {
        try await withCheckedThrowingContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: path)
                p.arguments = args
                let out = Pipe(), errPipe = Pipe()
                p.standardOutput = out
                p.standardError = errPipe
                var inPipe: Pipe?
                if let stdin, !stdin.isEmpty {
                    let pipe = Pipe()
                    p.standardInput = pipe
                    inPipe = pipe
                }
                do {
                    try p.run()
                } catch {
                    cont.resume(throwing: AgentDesktopError.message("не удалось запустить agent-desktop: \(error.localizedDescription)"))
                    return
                }
                if let inPipe, let stdin {
                    inPipe.fileHandleForWriting.write(stdin.data(using: .utf8) ?? Data())
                    try? inPipe.fileHandleForWriting.close()
                }
                let outData = out.fileHandleForReading.readDataToEndOfFile()
                p.waitUntilExit()
                let outText = String(data: outData, encoding: .utf8) ?? ""
                if outText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    // agent-desktop printed nothing at all (not even an error
                    // envelope) — that's the one case worth a hard failure.
                    let errText = String(data: errPipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
                    cont.resume(throwing: AgentDesktopError.message(errText.isEmpty ? "agent-desktop не вернул ответ" : errText))
                    return
                }
                cont.resume(returning: (outText, p.terminationStatus))
            }
        }
    }
}
