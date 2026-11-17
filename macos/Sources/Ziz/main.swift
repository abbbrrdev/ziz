import AppKit
import Carbon

// Ziz for Mac. No window: an icon in the menu bar.
//   - hold ⌃⌥ anywhere and talk (like a walkie-talkie), release — Ziz looks at
//     the screen and answers: in words, by flying a pointer to the right button,
//     by pasting written text where the cursor is, or by doing it itself;
//   - ⌥Space — the island at the notch: say or type the same.
// Esc stops.
//
// Not linked: only computer control. Linked to Telegram/WhatsApp (menu →
// «Связать…», then send «связать 123456» to Ziz): the whole Ziz — cinema,
// reminders, memory — plus this computer, and it can be operated from the chat.

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem!
    private var stateItem: NSMenuItem!
    private var linkItem: NSMenuItem!
    private var unlinkItem: NSMenuItem!
    private var speakItem: NSMenuItem!
    private let island = IslandWindows()
    private let overlay = Overlay()
    private let listener = Listener()
    private let speaker = Speaker()
    private let ptt = PushToTalk()
    private enum VoiceMode { case none, island, ptt }
    private var voiceMode = VoiceMode.none
    private var holding = false               // ⌃⌥ is down
    private var askApp: NSRunningApplication? // the app in front when the person asked
    private var askShot: Shot?                // what the screen looked like then
    private var client: Client!
    private var hotkey: Hotkey?
    private var escMonitor: Any?
    private var localEsc: Any?
    private var busy = false
    private var linked = false
    private let device = Host.current().localizedName ?? "Mac"

    func applicationDidFinishLaunching(_ notification: Notification) {
        setupMenu()
        Permissions.request()

        if let url = serverURL() ?? askServer() {
            client = Client(base: url, token: Keychain.get("token") ?? "")
        } else {
            setState("⚠️ Не задан адрес сервера Ziz (меню → Адрес сервера…)")
        }

        island.model.onSubmit = { [weak self] text in self?.submit(text: text) }
        island.model.onTyping = { [weak self] in self?.typingStarted() }
        island.model.onCancel = { [weak self] in self?.cancel() }
        listener.onLevel = { [weak self] l in self?.island.model.level = CGFloat(l) }
        listener.onPartial = { [weak self] t in self?.heard(t) }
        listener.onFinished = { [weak self] text, wav in self?.voiceFinished(text, wav) }
        ptt.onEvent = { [weak self] e in self?.pushToTalk(e) }
        ptt.start()

        hotkey = Hotkey(keyCode: UInt32(kVK_Space), modifiers: UInt32(optionKey), id: 1) { [weak self] in
            self?.summon()
        }
        escMonitor = NSEvent.addGlobalMonitorForEvents(matching: .keyDown) { [weak self] e in
            if e.keyCode == UInt16(kVK_Escape) { Task { @MainActor in self?.cancel() } }
        }
        localEsc = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] e in
            if e.keyCode == UInt16(kVK_Escape) { self?.cancel(); return nil }
            return e
        }
        if client != nil { Task { await connect() } }
    }

    // MARK: server

    /// The server: set in the menu, or built in by build.sh (Info.plist), or ZIZ_SERVER for runs from Xcode.
    private func serverURL() -> URL? {
        let candidates = [
            UserDefaults.standard.string(forKey: "server"),
            ProcessInfo.processInfo.environment["ZIZ_SERVER"],
            Bundle.main.object(forInfoDictionaryKey: "ZizServer") as? String,
        ]
        for c in candidates {
            if let c, let u = URL(string: c), u.scheme?.hasPrefix("http") == true, u.host != nil { return u }
        }
        return nil
    }

    private func askServer() -> URL? {
        NSApp.activate(ignoringOtherApps: true)
        let a = NSAlert()
        a.messageText = "Адрес сервера Ziz"
        a.informativeText = "Например: http://192.168.1.85:8788"
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 320, height: 24))
        field.stringValue = UserDefaults.standard.string(forKey: "server") ?? "http://192.168.1.85:8788"
        a.accessoryView = field
        a.addButton(withTitle: "Сохранить")
        a.addButton(withTitle: "Отмена")
        a.window.initialFirstResponder = field
        guard a.runModal() == .alertFirstButtonReturn else { return nil }
        let v = field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let u = URL(string: v), u.scheme?.hasPrefix("http") == true, u.host != nil else { return nil }
        UserDefaults.standard.set(v, forKey: "server")
        return u
    }

    /// Without NSMicrophoneUsageDescription (e.g. run from Xcode as a bare
    /// executable) macOS kills the app on the first microphone access.
    private var voiceAvailable: Bool {
        Bundle.main.object(forInfoDictionaryKey: "NSMicrophoneUsageDescription") != nil && Listener.hasMicrophone
    }

    /// Same for Apple Speech (recognition on this Mac); without it the audio goes to the server.
    private var speechAvailable: Bool {
        Bundle.main.object(forInfoDictionaryKey: "NSSpeechRecognitionUsageDescription") != nil
    }

    private var ready: Bool { client != nil && !client.token.isEmpty }

    /// Remembers what the person is looking at, before any Ziz window shows up.
    private func rememberScreen() async {
        askApp = NSWorkspace.shared.frontmostApplication
        if askApp == NSRunningApplication.current { askApp = nil }
        askShot = try? await Screen.captureShot()
    }

    private func startListening(autoStop: Bool) async -> Bool {
        guard voiceAvailable, await Listener.micPermission() else { return false }
        var speech = false
        if speechAvailable { speech = await Listener.speechPermission() }
        listener.autoStop = autoStop
        do {
            try listener.start(useSpeech: speech)
            return true
        } catch {
            return false
        }
    }

    private func connect() async {
        if client.token.isEmpty {
            do {
                let (token, name) = try await client.register(name: device)
                Keychain.set("token", token)
                client.token = token
                setState("✅ \(name) — подключён к Ziz")
            } catch {
                setState("⚠️ Сервер Ziz недоступен: " + error.localizedDescription)
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                return await connect()
            }
        }
        await refreshMe()
        await pollLoop()
    }

    private func refreshMe() async {
        guard let me = try? await client.me() else { return }
        linked = me.linked
        setState(me.linked ? "✅ \(me.name) — связан с твоим Ziz" : "✅ \(me.name) — только управление компьютером")
        linkItem.title = me.linked ? "Связан с Telegram/WhatsApp ✓" : "Связать с Telegram/WhatsApp…"
        unlinkItem.isHidden = !me.linked && me.helpers == 0
    }

    private func pollLoop() async {
        while true {
            do {
                let job = try await client.poll(device: device, agentDesktopVersion: AgentDesktop.cachedVersion())
                guard let job else { continue }
                await handle(job)
            } catch is Unauthorized { // removed on the server: register again
                Keychain.delete("token")
                client.token = ""
                return await connect()
            } catch {
                setState("⚠️ Нет связи с сервером: " + error.localizedDescription)
                try? await Task.sleep(nanoseconds: 5_000_000_000)
                await refreshMe()
            }
        }
    }

    // MARK: hold ⌃⌥ — push-to-talk

    private func pushToTalk(_ e: PushToTalk.Event) {
        switch e {
        case .pressed:
            guard ready else { island.answer("Ziz ещё не подключился к серверу"); return }
            if busy { island.working(island.model.status); return }
            guard voiceAvailable else {
                island.answer("Голос недоступен в этой сборке — нажмите ⌥Space и напишите")
                return
            }
            holding = true
            speaker.stop()
            overlay.hide()
            if island.model.mode == .input { island.hide() }
            if listener.isRunning { listener.stop(send: false) }
            let front = NSWorkspace.shared.frontmostApplication
            island.showPill(appIcon: front == NSRunningApplication.current ? nil : front?.icon)
            Task {
                // listen first (words come fast), look at the screen meanwhile
                let ok = await startListening(autoStop: false)
                guard holding else { // released while macOS was asking for permissions
                    if ok { listener.stop(send: false) }
                    if !ok || voiceMode != .ptt { island.hidePill() }
                    return
                }
                guard ok else {
                    island.hidePill()
                    island.answer("Нет доступа к микрофону", hint: "Системные настройки → Конфиденциальность → Микрофон → Ziz")
                    return
                }
                voiceMode = .ptt
                await rememberScreen()
            }
        case .released:
            holding = false
            guard voiceMode == .ptt, listener.isRunning else { return }
            island.pillThinking()
            listener.stop(send: true) // → voiceFinished
        case .cancelled:
            holding = false
            if voiceMode == .ptt {
                listener.stop(send: false)
                voiceMode = .none
            }
            island.hidePill()
        }
    }

    private func heard(_ text: String) {
        switch voiceMode {
        case .ptt:
            island.model.live = text
            island.resizePill()
        case .island:
            island.model.hint = text
        case .none:
            break
        }
    }

    private func voiceFinished(_ text: String, _ wav: Data?) {
        let mode = voiceMode
        voiceMode = .none
        if mode == .island {
            island.stopListeningUI()
            guard island.model.mode == .input, island.model.text.isEmpty else { return }
        }
        guard !text.isEmpty || wav != nil else {
            if mode == .ptt {
                island.hidePill()
                island.answer("Не расслышал — подержите ⌃⌥ и скажите ещё раз", seconds: 4)
            } else {
                island.model.hint = "Не расслышал — скажите ещё раз (⌥Space) или напишите"
            }
            return
        }
        Task {
            var words = text
            if words.isEmpty, let wav {
                do {
                    words = try await client.transcribe(wav)
                } catch {
                    island.hidePill()
                    island.answer(error.localizedDescription)
                    return
                }
            }
            if mode == .ptt {
                island.model.live = words
                island.resizePill()
            }
            await ask(words, fromPill: mode == .ptt)
        }
    }

    /// Sends the request with the screenshot; the answer comes as a job.
    private func ask(_ text: String, fromPill: Bool) async {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { island.hidePill(); return }
        if !fromPill { island.working("«\(t)»") }
        if askShot == nil { await rememberScreen() }
        do {
            try await client.ask(text: t, shot: askShot, app: askApp?.localizedName ?? "")
        } catch {
            island.hidePill()
            island.answer(error.localizedDescription)
        }
    }

    // MARK: ⌥Space — the island

    private func summon() {
        guard ready else {
            island.answer("Ziz ещё не подключился к серверу")
            return
        }
        if busy {
            island.working(island.model.status) // just show what's going on
            return
        }
        if island.model.mode == .input {
            cancel()
            return
        }
        speaker.stop()
        overlay.hide()
        Task {
            await rememberScreen() // before the island takes the focus
            let canListen = UserDefaults.standard.object(forKey: "voice") as? Bool ?? true
            var listening = false
            if canListen { listening = await startListening(autoStop: true) }
            voiceMode = listening ? .island : .none
            island.showInput(listening: listening)
            if !listening {
                island.model.hint = voiceAvailable ? "" : "голос недоступен в этой сборке — напишите"
            }
        }
    }

    private func typingStarted() {
        if listener.isRunning, voiceMode == .island {
            listener.stop(send: false) // they'd rather type
            voiceMode = .none
            island.stopListeningUI()
            island.model.hint = ""
        }
    }

    private func submit(text: String) {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        if voiceMode == .island { listener.stop(send: false); voiceMode = .none }
        Task { await ask(t, fromPill: false) }
    }

    private func cancel() {
        if listener.isRunning { listener.stop(send: false) }
        voiceMode = .none
        island.hidePill()
        overlay.hide()
        if busy {
            island.working("Останавливаю…")
            Task { await client.stop() }
            return
        }
        island.hide()
    }

    // MARK: jobs from the server

    private func handle(_ job: Job) async {
        switch job.kind {
        case "screenshot", "step":
            island.hidePill()
            busy = true
            island.working((job.text ?? "").isEmpty ? "Работаю…" : job.text!)
            var result = JobResult(id: job.id, screenshot: nil, ok: true, error: nil)
            do {
                let missing = Permissions.missing
                if !missing.isEmpty {
                    throw ServerError(message: "включите для Ziz: " + missing.joined(separator: ", ") + " (Системные настройки → Конфиденциальность)")
                }
                for a in job.actions ?? [] {
                    try await Input.perform(a, overlay: overlay)
                    try await Task.sleep(nanoseconds: 150_000_000)
                }
                if job.kind == "step" { try await Task.sleep(nanoseconds: 700_000_000) }
                result.screenshot = try await Screen.capturePNG().base64EncodedString()
            } catch {
                result.ok = false
                result.error = error.localizedDescription
            }
            try? await client.send(result)
        case "confirm":
            island.working(job.text ?? "Продолжить?")
            NSApp.activate(ignoringOtherApps: true)
            let a = NSAlert()
            a.messageText = "Ziz спрашивает"
            a.informativeText = job.text ?? "Продолжить?"
            a.addButton(withTitle: "Да, продолжай")
            a.addButton(withTitle: "Нет, стоп")
            let ok = a.runModal() == .alertFirstButtonReturn
            try? await client.send(JobResult(id: job.id, screenshot: nil, ok: ok, error: nil))
        case "say":
            island.hidePill()
            busy = true
            island.working(job.text ?? "")
        case "answer":
            island.hidePill()
            let text = job.text ?? ""
            if let paste = job.paste, !paste.isEmpty {
                island.answer(text.isEmpty ? "Вставил текст" : text, hint: "⌘Z — убрать", seconds: 6)
                TextInserter.insert(paste, into: askApp)
            } else if let p = job.point, let shot = askShot {
                island.answer(text, seconds: 12)
                overlay.point(at: shot.toScreen(x: p.x, y: p.y), label: p.label ?? "", seconds: 10)
                speaker.say(text)
            } else {
                island.answer(text, seconds: 12)
                speaker.say(text)
            }
            askShot = nil
        case "done":
            busy = false
            overlay.hide()
            island.answer(job.text ?? "Готово")
            speaker.say(job.text ?? "Готово")
        case "linked":
            await refreshMe()
            island.answer(linked ? "Готово! Теперь ⌥Space — это весь Ziz: кино, напоминания и этот компьютер."
                                 : "Готово! Теперь тебе могут помогать из чата.", seconds: 8)
        case "exec":
            busy = true
            island.working("Запускаю \(job.agent ?? "агента")…")
            await runCodeAgentJob(job) { try await CodeAgentRunner.exec(job: $0) }
        case "push":
            busy = true
            island.working("Пушу ветку…")
            await runCodeAgentJob(job) { try await CodeAgentRunner.push(job: $0) }
        case "desk":
            // задача 44: run one agent-desktop command and send its JSON
            // envelope back exactly as printed — this client never parses it.
            let result: JobResult
            do {
                result = try await AgentDesktop.run(job: job)
            } catch {
                result = JobResult(id: job.id, screenshot: nil, ok: false, error: error.localizedDescription)
            }
            try? await client.send(result)
        default:
            break
        }
    }

    /// Shared tail for "exec"/"push" (задача 28): run it, send whatever
    /// comes back (diff/remote or an error) to the server, then settle the UI.
    private func runCodeAgentJob(_ job: Job, _ action: (Job) async throws -> JobResult) async {
        let result: JobResult
        do {
            result = try await action(job)
        } catch {
            result = JobResult(id: job.id, screenshot: nil, ok: false, error: error.localizedDescription, diff: nil, remote: nil)
        }
        try? await client.send(result)
        busy = false
        island.hide()
    }

    // MARK: menu

    private func setupMenu() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        if let img = NSImage(systemSymbolName: "sparkle", accessibilityDescription: "Ziz") {
            img.isTemplate = true
            statusItem.button?.image = img
        } else {
            statusItem.button?.title = "Z"
        }
        let menu = NSMenu()
        stateItem = NSMenuItem(title: "Подключаюсь…", action: nil, keyEquivalent: "")
        stateItem.isEnabled = false
        menu.addItem(stateItem)
        menu.addItem(.separator())
        let hold = NSMenuItem(title: "Удерживайте ⌃⌥ и говорите", action: nil, keyEquivalent: "")
        hold.isEnabled = false
        menu.addItem(hold)
        add(menu, "Спросить Ziz  ⌥Space", #selector(summonAction))
        add(menu, "Стоп  Esc", #selector(stopAction))
        menu.addItem(.separator())
        linkItem = add(menu, "Связать с Telegram/WhatsApp…", #selector(linkAction))
        unlinkItem = add(menu, "Отвязать", #selector(unlinkAction))
        unlinkItem.isHidden = true
        speakItem = add(menu, "Озвучивать ответы", #selector(speakAction))
        speakItem.state = speaker.enabled ? .on : .off
        add(menu, "Разрешения macOS…", #selector(permissionsAction))
        add(menu, "Адрес сервера…", #selector(serverAction))
        menu.addItem(.separator())
        menu.addItem(NSMenuItem(title: "Выйти из Ziz", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q"))
        statusItem.menu = menu
    }

    @discardableResult
    private func add(_ menu: NSMenu, _ title: String, _ action: Selector) -> NSMenuItem {
        let item = NSMenuItem(title: title, action: action, keyEquivalent: "")
        item.target = self
        menu.addItem(item)
        return item
    }

    private func setState(_ text: String) { stateItem?.title = text }

    @objc private func summonAction() { summon() }
    @objc private func stopAction() { cancel() }

    @objc private func linkAction() {
        guard client != nil, !client.token.isEmpty else { return }
        Task {
            do {
                let code = try await client.linkCode()
                island.answer("Напишите Ziz в Telegram или WhatsApp:  связать \(code)",
                              hint: "это ваш компьютер · или «помогать \(code)» — если вы помогаете человеку за ним · код живёт 10 минут",
                              seconds: 60)
            } catch {
                island.answer(error.localizedDescription)
            }
        }
    }

    @objc private func unlinkAction() {
        Task {
            try? await client.unlink()
            await refreshMe()
            island.answer("Отвязал. Теперь здесь только управление компьютером.")
        }
    }

    @objc private func serverAction() {
        guard let url = askServer() else { return }
        if client == nil || client.base != url {
            Keychain.delete("token") // another server: register anew
            client = Client(base: url)
            setState("Подключаюсь к \(url.host ?? "")…")
            Task { await connect() }
        }
    }

    @objc private func speakAction() {
        speaker.enabled.toggle()
        speakItem.state = speaker.enabled ? .on : .off
    }

    @objc private func permissionsAction() {
        Permissions.request()
        let missing = Permissions.missing
        let a = NSAlert()
        a.messageText = missing.isEmpty ? "Все разрешения есть" : "Нужны разрешения"
        a.informativeText = missing.isEmpty ? "Ziz видит экран и может управлять мышью."
            : "Системные настройки → Конфиденциальность и безопасность → " + missing.joined(separator: " и ") + " → включите Ziz."
        a.runModal()
    }
}

// main.swift top-level code runs on the main thread; tell the compiler so.
MainActor.assumeIsolated {
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    app.setActivationPolicy(.accessory)
    app.run()
}
