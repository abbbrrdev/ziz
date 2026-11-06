import AppKit
import SwiftUI

// The island: a black pill that grows out of the notch at the top of the
// screen (like Dynamic Island). It takes a typed request, shows what Ziz is
// doing and its answer. Plus the orb: a listening animation next to the cursor.

@MainActor
final class IslandModel: ObservableObject {
    enum Mode { case hidden, input, working, answer }

    @Published var mode: Mode = .hidden
    @Published var text = ""          // what the person types
    @Published var status = ""        // what Ziz is doing / its answer
    @Published var listening = false
    @Published var level: CGFloat = 0 // microphone loudness 0…1
    @Published var hint = ""          // small grey line under the status

    var onSubmit: ((String) -> Void)?
    var onTyping: (() -> Void)?
    var onCancel: (() -> Void)?
}

struct IslandView: View {
    @ObservedObject var model: IslandModel
    @FocusState private var focused: Bool

    var body: some View {
        VStack(spacing: 0) {
            content
                .padding(.horizontal, 20)
                .padding(.top, 10)
                .padding(.bottom, 14)
        }
        .frame(width: 560)
        .background(
            UnevenRoundedRectangle(bottomLeadingRadius: 26, bottomTrailingRadius: 26, style: .continuous)
                .fill(Color.black)
        )
        .animation(.spring(response: 0.35, dampingFraction: 0.8), value: model.mode)
        .onAppear { focused = model.mode == .input }
        .onChange(of: model.mode) { _, m in focused = m == .input }
    }

    @ViewBuilder private var content: some View {
        switch model.mode {
        case .hidden:
            EmptyView()
        case .input:
            HStack(spacing: 12) {
                Waveform(level: model.listening ? model.level : 0, active: model.listening)
                    .frame(width: 34, height: 22)
                TextField("", text: $model.text, prompt: Text(model.listening ? "Говорите… или напишите" : "Напишите, что сделать").foregroundColor(.gray))
                    .textFieldStyle(.plain)
                    .font(.system(size: 17, weight: .medium))
                    .foregroundColor(.white)
                    .focused($focused)
                    .onSubmit { model.onSubmit?(model.text) }
                    .onChange(of: model.text) { _, t in if !t.isEmpty { model.onTyping?() } }
                Text("esc").font(.system(size: 11, weight: .semibold, design: .monospaced)).foregroundColor(.gray)
            }
            .frame(height: 34)
        case .working, .answer:
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 10) {
                    if model.mode == .working {
                        ProgressView().controlSize(.small).tint(.white)
                    } else {
                        Image(systemName: "sparkle").foregroundColor(.white)
                    }
                    Text(model.status)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundColor(.white)
                        .lineLimit(6)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                }
                if !model.hint.isEmpty {
                    Text(model.hint).font(.system(size: 12)).foregroundColor(.gray)
                }
            }
        }
    }
}

/// Five bars that dance with the voice.
struct Waveform: View {
    var level: CGFloat
    var active: Bool

    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: !active)) { t in
            let time = t.date.timeIntervalSinceReferenceDate
            HStack(alignment: .center, spacing: 3) {
                ForEach(0..<5) { i in
                    let wave = active ? (0.35 + 0.65 * abs(sin(time * 7 + Double(i) * 0.9))) : 0.25
                    Capsule().fill(Color.white)
                        .frame(width: 4, height: max(4, 22 * CGFloat(wave) * (active ? max(0.25, level * 1.4) : 1)))
                }
            }
        }
    }
}

/// The listening orb next to the cursor: soft rings that breathe with the voice.
struct OrbView: View {
    @ObservedObject var model: IslandModel

    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 30)) { t in
            let time = t.date.timeIntervalSinceReferenceDate
            ZStack {
                ForEach(0..<3) { i in
                    let p = (time * 0.8 + Double(i) / 3).truncatingRemainder(dividingBy: 1)
                    Circle()
                        .stroke(Color.white.opacity(0.55 * (1 - p)), lineWidth: 2)
                        .frame(width: 26 + 50 * p + 30 * model.level, height: 26 + 50 * p + 30 * model.level)
                }
                Circle().fill(Color.black.opacity(0.85))
                    .frame(width: 30 + 10 * model.level, height: 30 + 10 * model.level)
                Image(systemName: "mic.fill").font(.system(size: 13, weight: .bold)).foregroundColor(.white)
            }
            .frame(width: 120, height: 120)
        }
    }
}

/// A panel that can take keyboard input without activating the app (like Spotlight).
final class KeyPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
}

@MainActor
final class IslandWindows {
    let model = IslandModel()
    private let island: KeyPanel
    private let orb: NSPanel
    private var hideWork: DispatchWorkItem?

    init() {
        island = KeyPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        island.isOpaque = false
        island.backgroundColor = .clear
        island.hasShadow = true
        island.level = NSWindow.Level(rawValue: NSWindow.Level.mainMenu.rawValue + 2) // over the menu bar, at the notch
        island.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenAuxiliary, .ignoresCycle]
        island.sharingType = .none
        island.isMovable = false
        let host = NSHostingView(rootView: IslandView(model: model))
        host.sizingOptions = [.intrinsicContentSize]
        island.contentView = host

        orb = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 120, height: 120), styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        orb.isOpaque = false
        orb.backgroundColor = .clear
        orb.hasShadow = false
        orb.ignoresMouseEvents = true
        orb.level = .screenSaver
        orb.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenAuxiliary, .ignoresCycle]
        orb.sharingType = .none
        orb.contentView = NSHostingView(rootView: OrbView(model: model))
    }

    var isOpen: Bool { model.mode != .hidden }

    /// Places the island at the top centre, under (or around) the notch.
    private func place() {
        guard let screen = NSScreen.screens.first else { return }
        island.contentView?.layoutSubtreeIfNeeded()
        let size = island.contentView?.fittingSize ?? NSSize(width: 560, height: 60)
        let f = screen.frame
        island.setFrame(NSRect(x: f.midX - size.width / 2, y: f.maxY - size.height, width: size.width, height: size.height), display: true)
    }

    func showInput(listening: Bool) {
        hideWork?.cancel()
        model.text = ""
        model.hint = ""
        model.listening = listening
        model.mode = .input
        place()
        island.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        if listening {
            let p = NSEvent.mouseLocation
            orb.setFrameOrigin(NSPoint(x: p.x - 60, y: p.y - 60))
            orb.orderFrontRegardless()
        }
    }

    func stopListeningUI() {
        model.listening = false
        model.level = 0
        orb.orderOut(nil)
    }

    func working(_ text: String) {
        hideWork?.cancel()
        stopListeningUI()
        model.status = text
        model.hint = "esc — остановить"
        model.mode = .working
        place()
        island.orderFrontRegardless()
        if island.isKeyWindow { island.resignKey() }
    }

    func answer(_ text: String, hint: String = "", seconds: Double = 9) {
        hideWork?.cancel()
        stopListeningUI()
        model.status = text
        model.hint = hint
        model.mode = .answer
        place()
        island.orderFrontRegardless()
        let work = DispatchWorkItem { [weak self] in self?.hide() }
        hideWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds, execute: work)
    }

    func hide() {
        hideWork?.cancel()
        stopListeningUI()
        model.mode = .hidden
        island.orderOut(nil)
    }
}
