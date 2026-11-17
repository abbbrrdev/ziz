import Foundation

// Задача 44: runs agent-desktop (https://github.com/vercel-labs/agent-desktop,
// Apache-2.0) as a subprocess for every "desk" job and returns its JSON
// envelope to the server exactly as printed — this client never parses it,
// so a protocol change on agent-desktop's side never needs a client update.
//
// Packaging note (not done here — needs the actual binary + Xcode project
// changes, which this environment can't build/sign): bundle the native
// agent-desktop binary under the app's Resources (preferred over a Homebrew/
// npm install, which may be missing or a different version on a fresh Mac),
// and ship its LICENSE/NOTICE alongside it + a line in "О программе" per
// Apache-2.0. binaryPath() below falls back to common install locations so
// the app still works before that packaging step lands.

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
        return JobResult(id: job.id, screenshot: nil, ok: true, error: nil, envelope: stdout)
    }

    /// The version to report on every poll (empty = "no agent-desktop" —
    /// the server then always uses the legacy screenshot engine for this
    /// computer). Checked once per launch; agent-desktop only changes with
    /// an app update, which restarts the process anyway.
    private static var cached: String??
    static func cachedVersion() -> String {
        if let cached { return cached ?? "" }
        let v = detectVersion()
        cached = v
        return v ?? ""
    }

    private static func detectVersion() -> String? {
        guard let bin = binaryPath() else { return nil }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: bin)
        p.arguments = ["--version"]
        let out = Pipe()
        p.standardOutput = out
        p.standardError = Pipe()
        do {
            try p.run()
        } catch {
            return nil
        }
        p.waitUntilExit()
        guard p.terminationStatus == 0 else { return nil }
        let text = String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
        let v = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return v.isEmpty ? nil : v
    }

    /// Bundled binary first (once packaging adds it), then common install
    /// locations, then a bare name for a shell-inherited PATH.
    private static func binaryPath() -> String? {
        if let bundled = Bundle.main.url(forResource: "agent-desktop", withExtension: nil)?.path,
           FileManager.default.isExecutableFile(atPath: bundled) {
            return bundled
        }
        let candidates = ["/opt/homebrew/bin", "/usr/local/bin", NSHomeDirectory() + "/.npm-global/bin"]
        for base in candidates {
            let p = base + "/agent-desktop"
            if FileManager.default.isExecutableFile(atPath: p) { return p }
        }
        return which("agent-desktop")
    }

    private static func which(_ name: String) -> String? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/which")
        p.arguments = [name]
        let out = Pipe()
        p.standardOutput = out
        p.standardError = Pipe()
        guard (try? p.run()) != nil else { return nil }
        p.waitUntilExit()
        guard p.terminationStatus == 0 else { return nil }
        let path = String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return (path?.isEmpty ?? true) ? nil : path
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
