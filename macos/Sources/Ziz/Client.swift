import Foundation

// Wire types — the same JSON as internal/desktop on the server.

struct AskPoint: Codable {
    var x: Int
    var y: Int
    var label: String?
}

struct Job: Codable {
    var id: String
    var kind: String // confirm | say | answer | linked | done | exec | push | desk | paste | open_url
    var text: String?
    var point: AskPoint? // answer: fly the pointer here (pixels of the screenshot sent with the question)
    var paste: String?   // answer: paste this where the cursor is; also: the text for kind=="paste"

    // exec | push (задача 28, internal/codeagent): run a coding agent's CLI
    // in dir on a throwaway branch, or push an already-run branch.
    var dir: String?
    var agent: String?
    var branch: String?

    // desk (задача 44): one agent-desktop CLI command. command is the
    // subcommand ("click", "set-value", …), args are its positional/flag
    // arguments in order. stdin, when present, must be piped to the
    // agent-desktop subprocess's own stdin (its --stdin flag) rather than
    // appended to args — never put sensitive text where another local
    // process (`ps`) could read it.
    var command: String?
    var args: [String]?
    var stdin: String?
    // thought (задача 46): the model's own one-line explanation of this
    // step, purely for logging — this client never acts on it.
    var thought: String?
    // url (задача "desktop ux round 2" п.7): kind=="open_url" — open this
    // address with the system's default browser instead of typing it into
    // an address bar.
    var url: String?

    // read_file | write_file (задача 46, документы по образцу): fileQuery
    // is read_file's fuzzy name to find; fileName/fileData are write_file's
    // name-to-save-as and base64 bytes. Explicit CodingKeys below because
    // the server's JSON uses snake_case for these multi-word fields.
    var fileQuery: String?
    var fileName: String?
    var fileData: String?

    enum CodingKeys: String, CodingKey {
        case id, kind, text, point, paste, dir, agent, branch, command, args, stdin, thought, url
        case fileQuery = "file_query"
        case fileName = "file_name"
        case fileData = "file_data"
    }
}

struct JobResult: Codable {
    var id: String
    var ok: Bool
    var error: String?

    // exec | push: diff is `git diff --stat` after the CLI ran; remote is
    // `git remote get-url origin`, so the server can find owner/repo for the PR.
    var diff: String?
    var remote: String?
    // exec only: true when this computer refused to commit (a staged file
    // looked like a secret or was too large) — reasons says why; diff/remote
    // stay nil, nothing was committed.
    var blocked: Bool?
    var reasons: [String]?

    // desk: the agent-desktop JSON envelope, exactly as the subprocess
    // printed it to stdout — this client never parses or edits it.
    var envelope: String?

    // read_file (задача 46): exactly one match → fileData (base64) +
    // fileMime/fileName; several plausible matches → fileCandidates, so
    // the server can ask which one instead of guessing. write_file just
    // echoes fileName back on success.
    var fileName: String?
    var fileMime: String?
    var fileData: String?
    var fileCandidates: [FileCandidateWire]?

    enum CodingKeys: String, CodingKey {
        case id, ok, error, diff, remote, blocked, reasons, envelope
        case fileName = "file_name"
        case fileMime = "file_mime"
        case fileData = "file_data"
        case fileCandidates = "file_candidates"
    }
}

/// One fuzzy-match candidate read_file found when the name wasn't unique.
struct FileCandidateWire: Codable {
    var name: String
    var size: Int64
}

/// The server doesn't know this computer (it was removed): register again.
struct Unauthorized: Error, LocalizedError {
    var errorDescription: String? { "сервер не узнал этот компьютер" }
}

struct ServerError: Error, LocalizedError {
    let message: String
    var errorDescription: String? { message }
}

/// Talks to Ziz on the server: registers this computer, long-polls for
/// jobs, returns results, sends requests.
final class Client {
    let base: URL
    var token: String
    private let session: URLSession

    init(base: URL, token: String = "") {
        self.base = base
        self.token = token
        let cfg = URLSessionConfiguration.default
        cfg.timeoutIntervalForRequest = 40 // the server holds a poll up to 25 s
        cfg.timeoutIntervalForResource = 120
        session = URLSession(configuration: cfg)
    }

    private func request(_ path: String, query: [URLQueryItem] = [], body: Data? = nil) -> URLRequest {
        var comps = URLComponents(url: base.appendingPathComponent(path), resolvingAgainstBaseURL: false)!
        if !query.isEmpty { comps.queryItems = query }
        var req = URLRequest(url: comps.url!)
        req.httpMethod = "POST"
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = body
        return req
    }

    private func check(_ resp: URLResponse, _ data: Data) throws {
        guard let http = resp as? HTTPURLResponse else { throw ServerError(message: "нет ответа") }
        if http.statusCode == 401 { throw Unauthorized() }
        if http.statusCode >= 300 && http.statusCode != 204 {
            if let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any], let msg = obj["error"] as? String {
                throw ServerError(message: msg)
            }
            throw ServerError(message: "сервер ответил \(http.statusCode)")
        }
    }

    /// Waits for the next job; nil when there is none yet. agentDesktopVersion
    /// (задача 44), when non-empty, tells the server this computer can run
    /// agent-desktop commands — empty means "legacy client", so the server
    /// keeps driving it with the old screenshot-based engine regardless of
    /// ZIZ_DESKTOP_ENGINE.
    func poll(device: String, agentDesktopVersion: String) async throws -> Job? {
        var query = [URLQueryItem(name: "device", value: device), URLQueryItem(name: "os", value: "mac")]
        if !agentDesktopVersion.isEmpty {
            query.append(URLQueryItem(name: "agent_desktop", value: agentDesktopVersion))
        }
        let (data, resp) = try await session.data(for: request("desktop/poll", query: query))
        try check(resp, data)
        if (resp as? HTTPURLResponse)?.statusCode == 204 || data.isEmpty { return nil }
        return try JSONDecoder().decode(Job.self, from: data)
    }

    /// `envelope` must reach the server as nested JSON (an object), not an
    /// escaped string — Go decodes it with json.RawMessage, which only
    /// accepts a real JSON value in that position. JobResult is Codable for
    /// every other field, so send() encodes it normally and then re-parses
    /// just the envelope text back into a real JSON value before sending.
    func send(_ result: JobResult) async throws {
        var dict = (try JSONSerialization.jsonObject(with: try JSONEncoder().encode(result)) as? [String: Any]) ?? [:]
        if let raw = result.envelope, let rawData = raw.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: rawData) {
            dict["envelope"] = obj
        } else {
            dict.removeValue(forKey: "envelope")
        }
        let body = try JSONSerialization.data(withJSONObject: dict)
        let (data, resp) = try await session.data(for: request("desktop/result", body: body))
        try check(resp, data)
    }

    func startTask(_ text: String) async throws {
        let body = try JSONSerialization.data(withJSONObject: ["text": text])
        let (data, resp) = try await session.data(for: request("desktop/task", body: body))
        try check(resp, data)
    }

    /// The hotkey request: words + what's on the screen. The answer comes as an «answer» job.
    func ask(text: String, shot: Shot?, app: String) async throws {
        var body: [String: Any] = ["text": text, "app": app]
        if let shot {
            body["screenshot"] = shot.jpeg.base64EncodedString()
            body["width"] = shot.width
            body["height"] = shot.height
            // the real display size in points, so the server can rescale
            // agent-desktop's bounds (точка 4 задачи 45 — the teaching arrow
            // landed in the wrong place when the screenshot is downscaled
            // from a wider-than-1280pt screen, e.g. a MacBook with a notch).
            body["screen_width"] = Double(shot.screenWidth)
            body["screen_height"] = Double(shot.screenHeight)
        }
        let (data, resp) = try await session.data(for: request("desktop/ask", body: try JSONSerialization.data(withJSONObject: body)))
        try check(resp, data)
    }

    /// Speech to text on the server (when this Mac can't recognise speech itself).
    func transcribe(_ wav: Data) async throws -> String {
        var req = request("desktop/transcribe", body: wav)
        req.setValue("audio/wav", forHTTPHeaderField: "Content-Type")
        req.timeoutInterval = 90
        let (data, resp) = try await session.data(for: req)
        try check(resp, data)
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        return obj?["text"] as? String ?? ""
    }

    /// Sends the spoken request (WAV); returns what the server heard.
    func voice(_ wav: Data) async throws -> String {
        var req = request("desktop/voice", body: wav)
        req.setValue("audio/wav", forHTTPHeaderField: "Content-Type")
        req.timeoutInterval = 90
        let (data, resp) = try await session.data(for: req)
        try check(resp, data)
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        return obj?["text"] as? String ?? ""
    }

    /// Self-registration of a fresh install: returns the token and the name the server gave.
    func register(name: String) async throws -> (token: String, name: String) {
        let body = try JSONSerialization.data(withJSONObject: ["name": name, "os": "mac"])
        let (data, resp) = try await session.data(for: request("desktop/register", body: body))
        try check(resp, data)
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        guard let t = obj?["token"] as? String, !t.isEmpty else { throw ServerError(message: "сервер не выдал токен") }
        return (t, obj?["name"] as? String ?? name)
    }

    struct Me { var name: String; var linked: Bool; var helpers: Int }

    func me() async throws -> Me {
        let (data, resp) = try await session.data(for: request("desktop/me"))
        try check(resp, data)
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
        return Me(name: obj["name"] as? String ?? "", linked: obj["linked"] as? Bool ?? false, helpers: obj["helpers"] as? Int ?? 0)
    }

    func linkCode() async throws -> String {
        let (data, resp) = try await session.data(for: request("desktop/link-code"))
        try check(resp, data)
        let obj = try JSONSerialization.jsonObject(with: data) as? [String: Any]
        return obj?["code"] as? String ?? ""
    }

    func unlink() async throws {
        let (data, resp) = try await session.data(for: request("desktop/unlink"))
        try check(resp, data)
    }

    /// source (задача "desktop ux round 2" п.5) — who asked to stop
    /// («остров», «esc», «голос», «меню», «хоткей») — travels into the
    /// server's "desktop: task done" log as reason=stopped:<source>.
    func stop(source: String) async {
        let body = try? JSONSerialization.data(withJSONObject: ["source": source])
        _ = try? await session.data(for: request("desktop/stop", body: body))
    }
}
