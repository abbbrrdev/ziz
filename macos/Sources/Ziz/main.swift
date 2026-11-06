import AppKit
import Carbon

// Ziz for Mac. No window: an icon in the menu bar, ⌥Space anywhere — an orb
// next to the cursor listens, the island at the notch takes typed text, and
// Ziz does the task with the mouse and keyboard. Esc stops.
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

        let server = UserDefaults.standard.string(forKey: "server")
            ?? (Bundle.main.object(forInfoDictionaryKey: "ZizServer") as? String) ?? ""
        guard let url = URL(string: server), url.scheme?.hasPrefix("http") == true else {
            setState("⚠️ Не задан адрес сервера Ziz")
            return
        }
        client = Client(base: url, token: Keychain.get("token") ?? "")

        island.model.onSubmit = { [weak self] text in self?.submit(text: text) }
        island.model.onTyping = { [weak self] in self?.typingStarted() }
        island.model.onCancel = { [weak self] in self?.cancel() }
        listener.onLevel = { [weak self] l in self?.island.model.level = CGFloat(l) }
        listener.onFinished = { [weak self] wav in self?.voiceFinished(wav) }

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
        Task { await connect() }
    }

    // MARK: server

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
                let job = try await client.poll(device: device)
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

    // MARK: ⌥Space

    private func summon() {
        guard client != nil, !client.token.isEmpty else {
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
        Task {
            let canListen = Listener.hasMicrophone && UserDefaults.standard.object(forKey: "voice") as? Bool ?? true
            var listening = false
            if canListen, await Listener.permission() {
                do {
                    try listener.start()
                    listening = true
                } catch {
                    listening = false
                }
            }
            island.showInput(listening: listening)
            if !listening {
                island.model.hint = Listener.hasMicrophone ? "" : "микрофона нет — напишите"
            }
        }
    }

    private func typingStarted() {
        if listener.isRunning {
            listener.stop(send: false) // they'd rather type
            island.stopListeningUI()
        }
    }

    private func voiceFinished(_ wav: Data?) {
        island.stopListeningUI()
        guard island.model.mode == .input, island.model.text.isEmpty else { return }
        guard let wav else {
            island.model.hint = "Не расслышал — скажите ещё раз (⌥Space) или напишите"
            return
        }
        island.working("Слушаю, что вы сказали…")
        Task {
            do {
                let text = try await client.voice(wav)
                island.working("«\(text)»")
            } catch {
                island.answer(error.localizedDescription)
            }
        }
    }

    private func submit(text: String) {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        listener.stop(send: false)
        island.working(linked ? "Думаю…" : "Принял: \(t)")
        Task {
            do { try await client.startTask(t) } catch { island.answer(error.localizedDescription) }
        }
    }

    private func cancel() {
        if listener.isRunning { listener.stop(send: false) }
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
            busy = true
            island.working(job.text ?? "")
        case "answer":
            island.answer(job.text ?? "", seconds: 12)
            speaker.say(job.text ?? "")
        case "done":
            busy = false
            overlay.hide()
            island.answer(job.text ?? "Готово")
            speaker.say(job.text ?? "Готово")
        case "linked":
            await refreshMe()
            island.answer(linked ? "Готово! Теперь ⌥Space — это весь Ziz: кино, напоминания и этот компьютер."
                                 : "Готово! Теперь тебе могут помогать из чата.", seconds: 8)
        default:
            break
        }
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
        add(menu, "Спросить Ziz  ⌥Space", #selector(summonAction))
        add(menu, "Стоп  Esc", #selector(stopAction))
        menu.addItem(.separator())
        linkItem = add(menu, "Связать с Telegram/WhatsApp…", #selector(linkAction))
        unlinkItem = add(menu, "Отвязать", #selector(unlinkAction))
        unlinkItem.isHidden = true
        speakItem = add(menu, "Озвучивать ответы", #selector(speakAction))
        speakItem.state = speaker.enabled ? .on : .off
        add(menu, "Разрешения macOS…", #selector(permissionsAction))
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

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.accessory)
app.run()
