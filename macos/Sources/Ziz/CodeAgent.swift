import Foundation

// Задача 28, desktop mode: runs a coding agent's CLI (claude -p / codex exec)
// in a folder the person whitelisted on the server, in its own throwaway
// branch, and reports back a diff — nothing is pushed until a later "push"
// job, which only happens after the person said "да" in chat.
//
// internal/codeagent on the server never sees this computer's filesystem —
// it only gets back `git diff --stat` and the origin remote (or, if this
// file blocked the commit, a list of reasons with no file contents).
//
// Cursor is refused before it ever gets here (server-side, DesktopRunner.
// Start): cursor-agent's print mode (-p --force) has no sandbox at all, so
// it isn't offered in desktop mode — only through GitHub's @cursor mention.

enum CodeAgentError: Error, LocalizedError {
    case message(String)
    var errorDescription: String? {
        switch self {
        case .message(let m): return m
        }
    }
}

struct CodeAgentRunner {
    static func exec(job: Job) async throws -> JobResult {
        guard let dir = job.dir, !dir.isEmpty else { throw CodeAgentError.message("сервер не передал папку") }
        guard let branch = job.branch, !branch.isEmpty else { throw CodeAgentError.message("сервер не передал ветку") }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: dir, isDirectory: &isDir), isDir.boolValue else {
            throw CodeAgentError.message("папки «\(dir)» нет на этом компьютере")
        }
        _ = try await run("/usr/bin/git", ["-C", dir, "rev-parse", "--is-inside-work-tree"], cwd: dir)

        // Snapshot every local branch's commit before letting the agent
        // anywhere near the repo, so we can tell afterwards whether it
        // stayed inside the branch we made for it.
        let before = try await refSnapshot(dir: dir)
        _ = try await run("/usr/bin/git", ["-C", dir, "checkout", "-b", branch], cwd: dir)

        let instruction = job.text ?? ""
        switch job.agent {
        case "claude":
            // --tools restricts which built-in tools exist at all (not just
            // "ask before using" — see code.claude.com/docs/en/cli-reference):
            // no Bash, no WebFetch/WebSearch, no network. --disallowedTools
            // also removes MCP tools, in case this Mac's Claude config adds
            // any (those could reach the network too).
            _ = try await run(cliPath("claude"), [
                "-p", instruction,
                "--permission-mode", "acceptEdits",
                "--tools", "Read,Edit,Write,Glob,Grep",
                "--disallowedTools", "mcp__*",
            ], cwd: dir)
        case "codex":
            // workspace-write already defaults network_access to false, but
            // say so explicitly: a person's own ~/.codex/config.toml could
            // otherwise have flipped the default to true.
            _ = try await run(cliPath("codex"), [
                "-c", "sandbox_workspace_write.network_access=false",
                "exec", instruction,
                "--sandbox", "workspace-write",
                "--full-auto",
            ], cwd: dir)
        default:
            throw CodeAgentError.message("агент «\(job.agent ?? "")» не поддерживается этим компьютером")
        }

        // Before any git write: did the agent stay on its own branch, and
        // leave every other branch exactly where it was?
        let currentBranch = try await run("/usr/bin/git", ["-C", dir, "rev-parse", "--abbrev-ref", "HEAD"], cwd: dir)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard currentBranch == branch else {
            throw CodeAgentError.message("агент переключил ветку на «\(currentBranch)» — стоп, ничего не коммичу и не пушу")
        }
        let after = try await refSnapshot(dir: dir)
        for (name, sha) in after where name != branch {
            if before[name] != sha {
                throw CodeAgentError.message("агент изменил ветку «\(name)» — стоп, ничего не коммичу и не пушу")
            }
        }

        _ = try await run("/usr/bin/git", ["-C", dir, "add", "-A"], cwd: dir)
        let blockReasons = try await scanStaged(dir: dir)
        if !blockReasons.isEmpty {
            _ = try? await run("/usr/bin/git", ["-C", dir, "reset"], cwd: dir) // unstage; never commit
            return JobResult(id: job.id, screenshot: nil, ok: true, error: nil, diff: nil, remote: nil, blocked: true, reasons: blockReasons)
        }

        let diff = try await run("/usr/bin/git", ["-C", dir, "diff", "--cached", "--stat"], cwd: dir)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if diff.isEmpty {
            return JobResult(id: job.id, screenshot: nil, ok: true, error: nil, diff: "", remote: nil)
        }
        let message = instruction.isEmpty ? "Ziz: \(job.agent ?? "агент")" : instruction
        _ = try await run("/usr/bin/git", ["-C", dir, "commit", "-m", message], cwd: dir)
        let remote = try await run("/usr/bin/git", ["-C", dir, "remote", "get-url", "origin"], cwd: dir)
        return JobResult(id: job.id, screenshot: nil, ok: true, error: nil,
                          diff: diff, remote: remote.trimmingCharacters(in: .whitespacesAndNewlines))
    }

    static func push(job: Job) async throws -> JobResult {
        guard let dir = job.dir, !dir.isEmpty, let branch = job.branch, !branch.isEmpty else {
            throw CodeAgentError.message("сервер не передал папку или ветку")
        }
        // Defense in depth: the server already only ever generates ziz/*
        // branches and refuses to push anything else, but this is the
        // process that actually talks to origin, so it checks too.
        guard branch.hasPrefix("ziz/") else {
            throw CodeAgentError.message("ветка «\(branch)» не похожа на созданную Ziz — не пушу")
        }
        _ = try await run("/usr/bin/git", ["-C", dir, "push", "-u", "origin", branch], cwd: dir)
        return JobResult(id: job.id, screenshot: nil, ok: true, error: nil, diff: nil, remote: nil)
    }

    // MARK: - pre-commit scan

    private static let maxStagedFileBytes = 5 * 1024 * 1024
    private static let secretContentMarkers = ["PRIVATE KEY", "sk-", "ghp_", "AKIA", "xox"]

    /// Everything staged for commit, checked by name, size, then (for small
    /// text files only) content — Ziz's server never sees any of this, only
    /// the short reason strings this returns.
    private static func scanStaged(dir: String) async throws -> [String] {
        let names = try await run("/usr/bin/git", ["-C", dir, "diff", "--cached", "--name-only"], cwd: dir)
        var reasons: [String] = []
        for rel in names.split(separator: "\n").map(String.init) where !rel.isEmpty {
            let full = dir + "/" + rel
            if suspiciousName(rel) {
                reasons.append("\(rel): похоже на секрет по имени файла")
                continue
            }
            let size = try? FileManager.default.attributesOfItem(atPath: full)[.size] as? Int
            if let size, size > maxStagedFileBytes {
                reasons.append("\(rel): \(size / (1024 * 1024)) МБ (больше 5 МБ)")
                continue
            }
            if suspiciousContent(atPath: full, size: size) {
                reasons.append("\(rel): похоже на секрет по содержимому")
            }
        }
        return reasons
    }

    private static func suspiciousName(_ relPath: String) -> Bool {
        let base = (relPath.lowercased() as NSString).lastPathComponent
        if base == ".env" || base.hasPrefix(".env.") { return true }
        for suffix in [".pem", ".key", ".p12"] where base.hasSuffix(suffix) { return true }
        for prefix in ["id_rsa", "id_ed25519", "id_ecdsa"] where base.hasPrefix(prefix) { return true }
        if base.contains("credentials") { return true }
        if base.hasPrefix("service-account") && base.hasSuffix(".json") { return true }
        return false
    }

    private static func suspiciousContent(atPath path: String, size: Int?) -> Bool {
        guard let size, size > 0, size < 2 * 1024 * 1024 else { return false } // skip huge/binary-ish/empty
        guard let data = try? Data(contentsOf: URL(fileURLWithPath: path)), let text = String(data: data, encoding: .utf8) else { return false }
        return secretContentMarkers.contains { text.contains($0) }
    }

    // MARK: - git ref safety

    /// name (short) → commit sha for every local branch, so exec() can spot
    /// a branch the agent touched that it had no business touching.
    private static func refSnapshot(dir: String) async throws -> [String: String] {
        let out = try await run("/usr/bin/git", ["-C", dir, "for-each-ref", "--format=%(refname:short) %(objectname)", "refs/heads/"], cwd: dir)
        var m: [String: String] = [:]
        for line in out.split(separator: "\n") {
            let parts = line.split(separator: " ")
            if parts.count == 2 { m[String(parts[0])] = String(parts[1]) }
        }
        return m
    }

    // MARK: - process plumbing

    /// A Dock-launched app's PATH often lacks Homebrew/npm bin dirs where
    /// these CLIs usually land; check the common ones before falling back to
    /// a bare name (which still works if the person's shell PATH is inherited).
    private static func cliPath(_ name: String) -> String {
        let candidates = ["/opt/homebrew/bin", "/usr/local/bin", NSHomeDirectory() + "/.npm-global/bin", NSHomeDirectory() + "/.local/bin"]
        for base in candidates {
            let p = base + "/" + name
            if FileManager.default.isExecutableFile(atPath: p) { return p }
        }
        return name
    }

    @discardableResult
    private static func run(_ path: String, _ args: [String], cwd: String) async throws -> String {
        try await withCheckedThrowingContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                if path.hasPrefix("/") {
                    p.executableURL = URL(fileURLWithPath: path)
                    p.arguments = args
                } else {
                    // not an absolute path: let the shell resolve it from PATH
                    p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
                    p.arguments = [path] + args
                }
                p.currentDirectoryURL = URL(fileURLWithPath: cwd)
                let out = Pipe(), errPipe = Pipe()
                p.standardOutput = out
                p.standardError = errPipe
                do {
                    try p.run()
                } catch {
                    cont.resume(throwing: CodeAgentError.message("не удалось запустить \(path): \(error.localizedDescription)"))
                    return
                }
                p.waitUntilExit()
                let outText = String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
                if p.terminationStatus != 0 {
                    let errText = String(data: errPipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
                    let msg = errText.trimmingCharacters(in: .whitespacesAndNewlines)
                    cont.resume(throwing: CodeAgentError.message("\((path as NSString).lastPathComponent): \(msg.isEmpty ? outText : msg)"))
                    return
                }
                cont.resume(returning: outText)
            }
        }
    }
}
