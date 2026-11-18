import AppKit
import SwiftUI

// Задача 46 п.7: a real screen for all four permissions Ziz needs, shown at
// every launch where something is missing (not just the first) — a single
// "Дать доступ" button fires mic → speech → Accessibility → Screen Recording
// strictly in order, one system alert at a time. AX/Screen Recording route to
// System Settings instead of showing an alert, so this screen polls while
// it's open and updates its checkmarks live.

@MainActor
final class PermissionsScreenModel: ObservableObject {
    @Published var items: [Permissions.Item] = Permissions.allItems
    @Published var requesting = false
    @Published var needsRestart = false

    var allGranted: Bool { items.allSatisfy { $0.status == .granted } }

    func refresh() { items = Permissions.allItems }
}

struct PermissionsView: View {
    @ObservedObject var model: PermissionsScreenModel
    var onRequestAccess: () -> Void
    var onRestart: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text("Ziz нужны разрешения").font(.title2.bold())
            Text("Чтобы слышать вас, видеть экран и управлять компьютером мышью и клавиатурой.")
                .foregroundColor(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            VStack(alignment: .leading, spacing: 10) {
                ForEach(model.items, id: \.name) { item in
                    PermissionRow(item: item)
                }
            }

            if model.needsRestart {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Запись экрана выдана — применится после перезапуска.")
                        .foregroundColor(.secondary)
                    Button("Перезапустить Ziz") { onRestart() }
                        .buttonStyle(.borderedProminent)
                }
            } else if model.allGranted {
                Text("Готово ✅").foregroundColor(.secondary)
            } else {
                Button(model.requesting ? "Запрашиваю…" : "Дать доступ") { onRequestAccess() }
                    .buttonStyle(.borderedProminent)
                    .disabled(model.requesting)
            }
        }
        .padding(24)
        .frame(width: 380)
    }
}

private struct PermissionRow: View {
    let item: Permissions.Item

    // AX/Screen Recording never show a system "Разрешить" alert, so the
    // Settings button is their only path regardless of status; mic/speech
    // only need it once actually denied.
    private var showsSettingsButton: Bool {
        guard item.status != .granted else { return false }
        if item.status == .denied { return true }
        return item.name == "Универсальный доступ" || item.name == "Запись экрана"
    }

    var body: some View {
        HStack {
            Image(systemName: item.status == .granted ? "checkmark.circle.fill" : "circle")
                .foregroundColor(item.status == .granted ? .green : .secondary)
            Text(item.name)
            Spacer()
            if showsSettingsButton {
                Button("Открыть Настройки") { Permissions.open(item) }
                    .controlSize(.small)
            }
        }
    }
}

@MainActor
final class PermissionsScreen {
    let model = PermissionsScreenModel()
    private var window: NSWindow?
    private var pollTask: Task<Void, Never>?

    /// Shows the screen (creating it once) and starts polling AX/Screen
    /// Recording while it's visible — those two never call back, so this is
    /// the only way their checkmarks ever update without the person doing
    /// anything else in Ziz.
    func show() {
        model.refresh()
        logStatuses()
        if window == nil { buildWindow() }
        NSApp.activate(ignoringOtherApps: true)
        window?.center()
        window?.makeKeyAndOrderFront(nil)
        startPolling()
    }

    private func buildWindow() {
        let view = PermissionsView(
            model: model,
            onRequestAccess: { [weak self] in Task { await self?.runChain() } },
            onRestart: { [weak self] in self?.restart() }
        )
        let hosting = NSHostingView(rootView: view)
        let w = NSWindow(contentRect: .zero, styleMask: [.titled, .closable], backing: .buffered, defer: false)
        w.title = "Разрешения Ziz"
        w.contentView = hosting
        w.isReleasedWhenClosed = false
        window = w
    }

    private func logStatuses() {
        for item in model.items {
            let status = switch item.status {
            case .granted: "выдано"
            case .denied: "отказано"
            case .notDetermined: "не запрошено"
            }
            Log.ui.info("разрешение: \(item.name, privacy: .public) — \(status, privacy: .public)")
        }
    }

    /// Polls every 1.5 s while the window is visible — AX and Screen
    /// Recording are granted in System Settings, with no callback to Ziz.
    private func startPolling() {
        pollTask?.cancel()
        pollTask = Task { [weak self] in
            while let self, self.window?.isVisible == true {
                try? await Task.sleep(nanoseconds: 1_500_000_000)
                guard !Task.isCancelled, self.window?.isVisible == true else { return }
                self.model.refresh()
                if Permissions.screenRecording != .granted, !self.model.needsRestart {
                    if await Permissions.probeScreenRecordingGranted() {
                        self.model.needsRestart = true
                        Log.ui.info("разрешение: запись экрана выдана, нужен перезапуск")
                    }
                }
                if self.model.allGranted { Log.ui.info("разрешения: все выданы") }
            }
        }
    }

    /// Fires the four requests strictly in order — the next one only after
    /// the person has answered the previous (mic/speech genuinely wait for
    /// an alert; AX/Screen Recording don't wait for anything, they just
    /// route to System Settings, so "in order" there just means "not before
    /// mic/speech are settled").
    private func runChain() async {
        guard !model.requesting else { return }
        model.requesting = true
        Log.ui.info("разрешения: запуск цепочки запросов")
        if Permissions.microphone == .notDetermined {
            let ok = await Permissions.requestMicrophone()
            Log.ui.info("разрешение: микрофон — \(ok ? "выдан" : "отказан", privacy: .public)")
        }
        if Permissions.speech == .notDetermined {
            let ok = await Permissions.requestSpeech()
            Log.ui.info("разрешение: распознавание речи — \(ok ? "выдан" : "отказан", privacy: .public)")
        }
        if Permissions.accessibility != .granted {
            Permissions.requestAccessibility()
            Log.ui.info("разрешение: универсальный доступ — запрошен (ведёт в Настройки)")
        }
        if Permissions.screenRecording != .granted {
            Permissions.requestScreenRecording()
            Log.ui.info("разрешение: запись экрана — запрошена (ведёт в Настройки)")
        }
        model.refresh()
        model.requesting = false
    }

    private func restart() {
        Log.ui.info("перезапуск Ziz по запросу пользователя (запись экрана)")
        let url = Bundle.main.bundleURL
        let config = NSWorkspace.OpenConfiguration()
        config.createsNewApplicationInstance = true
        NSWorkspace.shared.openApplication(at: url, configuration: config) { _, _ in
            DispatchQueue.main.async { NSApp.terminate(nil) }
        }
    }
}
