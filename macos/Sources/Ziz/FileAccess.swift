import Foundation

// read_file / write_file (задача 46, документы по образцу): a document
// generated from a template and a source file (e.g. an invoice) needs to
// read both off the person's own computer — but only files they named
// themselves, and only from a short allowlist of folders, never anywhere
// else on disk. The matching rules here must stay in lockstep with
// windows/clientnativejobs.go's — see internal/desktop/files.go for the
// shared vocabulary (allowed extensions, size limit, folder list).
enum FileAccess {
    static let allowedExtensions: Set<String> = ["pdf", "docx", "xlsx", "txt", "png", "jpg", "jpeg"]
    static let maxBytes: Int = 20 << 20
    static let searchDirs = ["Desktop", "Documents", "Downloads"]

    struct Candidate { let url: URL; let size: Int64; let tier: Int }

    /// Lowercases, drops the extension, folds punctuation to spaces, and
    /// folds ё→е — so "Служебка_пример.docx" and "служебка пример" compare
    /// equal, and so does speech recognition dropping ё («Счет на оплату»
    /// for «Счёт на оплату», задача 46 доводка round 2 п.4).
    static func normalize(_ name: String) -> String {
        var s = name
        if let dot = s.lastIndex(of: "."), dot != s.startIndex {
            s = String(s[s.startIndex..<dot])
        }
        s = s.lowercased()
        s = s.replacingOccurrences(of: "ё", with: "е")
        for ch in ["-", "_", ",", "."] {
            s = s.replacingOccurrences(of: ch, with: " ")
        }
        return s.split(separator: " ").joined(separator: " ")
    }

    /// 3 = exact match, 2 = one contains the other, 1 = at least half the
    /// words overlap, 0 = no match. Candidates are kept only at the
    /// single highest tier found, so a close match never gets buried
    /// among many weak ones.
    static func tier(query: String, candidateNormalized: String) -> Int {
        let q = normalize(query)
        guard !q.isEmpty else { return 0 }
        if q == candidateNormalized { return 3 }
        if candidateNormalized.contains(q) || q.contains(candidateNormalized) { return 2 }
        let qWords = Set(q.split(separator: " ").map(String.init))
        let cWords = Set(candidateNormalized.split(separator: " ").map(String.init))
        if !qWords.isEmpty, qWords.intersection(cWords).count * 2 >= qWords.count { return 1 }
        return 0
    }

    static func search(query: String) -> [Candidate] {
        let fm = FileManager.default
        let home = fm.homeDirectoryForCurrentUser
        var all: [Candidate] = []
        for dir in searchDirs {
            let dirURL = home.appendingPathComponent(dir)
            guard let entries = try? fm.contentsOfDirectory(at: dirURL, includingPropertiesForKeys: [.fileSizeKey], options: [.skipsHiddenFiles]) else {
                continue
            }
            for url in entries {
                let ext = url.pathExtension.lowercased()
                guard allowedExtensions.contains(ext) else { continue }
                let t = tier(query: query, candidateNormalized: normalize(url.lastPathComponent))
                guard t > 0 else { continue }
                let size = Int64((try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0)
                all.append(Candidate(url: url, size: size, tier: t))
            }
        }
        guard let bestTier = all.map({ $0.tier }).max() else { return [] }
        return all.filter { $0.tier == bestTier }.sorted { $0.url.lastPathComponent < $1.url.lastPathComponent }
    }

    static func run(read job: Job) -> JobResult {
        let query = (job.fileQuery ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else {
            return JobResult(id: job.id, ok: false, error: "сервер не передал имя файла")
        }
        let matches = search(query: query)
        if matches.isEmpty {
            return JobResult(id: job.id, ok: false, error: "не нашёл файл «\(query)» на рабочем столе, в документах или загрузках")
        }
        if matches.count > 1 {
            let top = Array(matches.prefix(3)).map { FileCandidateWire(name: $0.url.lastPathComponent, size: $0.size) }
            return JobResult(id: job.id, ok: true, fileCandidates: top)
        }
        let one = matches[0]
        guard one.size <= maxBytes else {
            return JobResult(id: job.id, ok: false, error: "файл «\(one.url.lastPathComponent)» больше 20 МБ")
        }
        guard let data = try? Data(contentsOf: one.url) else {
            return JobResult(id: job.id, ok: false, error: "не удалось прочитать «\(one.url.lastPathComponent)»")
        }
        return JobResult(id: job.id, ok: true, fileName: one.url.lastPathComponent,
                          fileMime: mimeType(forExtension: one.url.pathExtension.lowercased()),
                          fileData: data.base64EncodedString())
    }

    static func run(write job: Job) -> JobResult {
        guard let rawName = job.fileName, !rawName.isEmpty,
              let b64 = job.fileData, let data = Data(base64Encoded: b64) else {
            return JobResult(id: job.id, ok: false, error: "сервер не передал файл для сохранения")
        }
        // lastPathComponent collapses any "../" the server-side name might
        // carry — write_file must never land outside the allowed folders
        // (задача 46 доводка п.6), same as the read side's own allowlist.
        let name = (rawName as NSString).lastPathComponent
        let dir = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Desktop")
        let dest = uniqueDestination(dir: dir, name: name)
        do {
            try data.write(to: dest)
            return JobResult(id: job.id, ok: true, fileName: dest.lastPathComponent)
        } catch {
            return JobResult(id: job.id, ok: false, error: "не удалось сохранить файл: \(error.localizedDescription)")
        }
    }

    /// Never overwrites an existing file — tries "name (2).ext", "name
    /// (3).ext", … until a free name turns up (задача 46 доводка п.6).
    static func uniqueDestination(dir: URL, name: String) -> URL {
        let fm = FileManager.default
        let first = dir.appendingPathComponent(name)
        if !fm.fileExists(atPath: first.path) {
            return first
        }
        let ext = (name as NSString).pathExtension
        let base = (name as NSString).deletingPathExtension
        var n = 2
        while true {
            let candidateName = ext.isEmpty ? "\(base) (\(n))" : "\(base) (\(n)).\(ext)"
            let candidate = dir.appendingPathComponent(candidateName)
            if !fm.fileExists(atPath: candidate.path) {
                return candidate
            }
            n += 1
        }
    }

    private static func mimeType(forExtension ext: String) -> String {
        switch ext {
        case "pdf": return "application/pdf"
        case "docx": return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
        case "xlsx": return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
        case "txt": return "text/plain"
        case "png": return "image/png"
        case "jpg", "jpeg": return "image/jpeg"
        default: return "application/octet-stream"
        }
    }
}
