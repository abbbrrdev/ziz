import AppKit
import SwiftUI

// Задача 45: Ziz's whole UI on Mac is exactly two things —
//   - a short text next to the cursor (the push-to-talk pill, ⌃⌥);
//   - the island growing out of the notch (⌥Space): a typed/spoken request,
//     what Ziz is doing, a confirmation, its answer.
// Both show three animated dots, never an app or Ziz icon.

@MainActor
final class IslandModel: ObservableObject {
    enum Mode { case hidden, input, working, confirm, answer }

    @Published var mode: Mode = .hidden
    @Published var text = ""          // what the person types
    @Published var status = ""        // what Ziz is doing / its answer
    @Published var listening = false
    @Published var level: CGFloat = 0 // microphone loudness 0…1
    @Published var hint = ""          // live transcript while listening / a small grey line / confirm wording

    var onSubmit: ((String) -> Void)?
    var onTyping: (() -> Void)?
    var onCancel: (() -> Void)?
    var onConfirm: ((Bool) -> Void)?

    // the pill next to the cursor (push-to-talk and, while listening, ⌥Space too)
    enum Pill { case hidden, listening, thinking }
    @Published var pill: Pill = .hidden
    @Published var live = "" // what's been heard/recognised so far
}

/// The notch-matching shape: flush with the screen's top edge, rounded only
/// at the bottom, with a hole cut where the physical notch is (none, on an
/// external monitor) — задача 45, "в духе Ping Island / Dynamic Island".
struct NotchIslandShape: Shape {
    var notchWidth: CGFloat
    var notchDepth: CGFloat
    var bottomRadius: CGFloat = 22

    nonisolated func path(in rect: CGRect) -> Path {
        var path = Path()
        path.addPath(flatTopRoundedBottom(rect, radius: bottomRadius))
        let depth = min(notchDepth, rect.height)
        if notchWidth > 0, depth > 0 {
            let hole = CGRect(x: rect.midX - notchWidth / 2, y: rect.minY, width: notchWidth, height: depth)
            path.addPath(flatTopRoundedBottom(hole, radius: min(depth, 10)))
        }
        return path
    }

    /// even-odd fill: the outer rect normally filled, the hole subtracted
    /// where the two paths overlap (.fill(style: FillStyle(eoFill: true))).
    private nonisolated func flatTopRoundedBottom(_ rect: CGRect, radius: CGFloat) -> Path {
        Path { p in
            let r = max(0, min(radius, rect.height, rect.width / 2))
            p.move(to: CGPoint(x: rect.minX, y: rect.minY))
            p.addLine(to: CGPoint(x: rect.maxX, y: rect.minY))
            p.addLine(to: CGPoint(x: rect.maxX, y: rect.maxY - r))
            p.addRelativeArc(center: CGPoint(x: rect.maxX - r, y: rect.maxY - r), radius: r, startAngle: .degrees(0), delta: .degrees(90))
            p.addLine(to: CGPoint(x: rect.minX + r, y: rect.maxY))
            p.addRelativeArc(center: CGPoint(x: rect.minX + r, y: rect.maxY - r), radius: r, startAngle: .degrees(90), delta: .degrees(90))
            p.closeSubpath()
        }
    }
}

struct IslandView: View {
    @ObservedObject var model: IslandModel
    var notch: IslandGeometry.Notch
    @FocusState private var focused: Bool

    private var empty: Bool { model.text.isEmpty && model.hint.isEmpty }
    private var isCompact: Bool { model.mode == .input && model.listening && empty }

    var body: some View {
        Group {
            if model.mode == .hidden {
                Color.clear.frame(width: 0, height: 0)
            } else {
                VStack(spacing: 0) {
                    content
                        .padding(.horizontal, 20)
                        .padding(.top, isCompact ? 0 : max(notch.depth + 6, 12))
                        .padding(.bottom, isCompact ? 0 : 14)
                }
                .frame(width: width, height: isCompact ? max(notch.depth, 30) : nil, alignment: .top)
                .background(
                    NotchIslandShape(notchWidth: notch.exists ? notch.width : 0, notchDepth: notch.depth)
                        .fill(Color.black, style: FillStyle(eoFill: true))
                )
            }
        }
        .animation(.spring(response: 0.38, dampingFraction: 0.72), value: model.mode)
        .animation(.spring(response: 0.38, dampingFraction: 0.72), value: empty)
        .onAppear { focused = model.mode == .input }
        .onChange(of: model.mode) { _, m in focused = m == .input }
    }

    private var width: CGFloat {
        switch model.mode {
        case .hidden: return 0
        case .input where empty: return IslandGeometry.compact(notch: notch).width
        default: return IslandGeometry.expandedWidth(notch: notch, contentWidth: 400)
        }
    }

    @ViewBuilder private var content: some View {
        switch model.mode {
        case .hidden:
            EmptyView()
        case .input where isCompact:
            ThreeDots(active: true, level: model.level).frame(width: 30, height: 20)
        case .input:
            HStack(spacing: 12) {
                ThreeDots(active: model.listening, level: model.level).frame(width: 30, height: 20)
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
        case .working:
            statusRow(spinner: true)
        case .confirm:
            VStack(alignment: .leading, spacing: 12) {
                statusLine
                HStack(spacing: 10) {
                    Button("Стоп") { model.onConfirm?(false) }.buttonStyle(IslandButtonStyle(filled: false))
                    Button("Продолжить") { model.onConfirm?(true) }.buttonStyle(IslandButtonStyle(filled: true))
                }
            }
        case .answer:
            statusRow(spinner: false)
        }
    }

    private func statusRow(spinner: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            statusLine(spinner: spinner)
            if !model.hint.isEmpty {
                Text(model.hint).font(.system(size: 12)).foregroundColor(.gray)
            }
        }
    }

    private var statusLine: some View { statusLine(spinner: false) }

    private func statusLine(spinner: Bool) -> some View {
        HStack(alignment: .top, spacing: 10) {
            ThreeDots(active: spinner, level: 0).frame(width: 24, height: 16).padding(.top, 3)
            Text(model.status)
                .font(.system(size: 15, weight: .medium))
                .foregroundColor(.white)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
    }
}

private struct IslandButtonStyle: ButtonStyle {
    var filled: Bool
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 13, weight: .semibold))
            .foregroundColor(filled ? .black : .white)
            .padding(.horizontal, 16).padding(.vertical, 8)
            .background(Capsule().fill(filled ? Color.white : Color.white.opacity(0.12)))
            .opacity(configuration.isPressed ? 0.7 : 1)
    }
}

/// Three dots that pulse in a wave — the one animated accent Ziz's UI uses,
/// next to the cursor and in the island; never an app or Ziz icon
/// (задача 45). level (0…1, mic loudness) adds a little extra life.
struct ThreeDots: View {
    var active: Bool
    var level: CGFloat = 0

    var body: some View {
        TimelineView(.animation(minimumInterval: 1 / 30, paused: !active)) { t in
            let time = t.date.timeIntervalSinceReferenceDate
            HStack(spacing: 5) {
                ForEach(0..<3) { i in
                    let phase = time * 3.4 - Double(i) * 0.45
                    let bounce = active ? max(0, sin(phase)) : 0
                    Circle()
                        .fill(Color.white.opacity(0.5 + 0.5 * bounce))
                        .frame(width: 7, height: 7)
                        .offset(y: -CGFloat(bounce) * (4 + 4 * level))
                }
            }
        }
    }
}

/// The pill next to the cursor: three dots, short text, nothing else —
/// while holding ⌃⌥ (push-to-talk) and the brief moment ⌥Space is still
/// listening before the island has anything to show.
struct PillView: View {
    @ObservedObject var model: IslandModel

    var body: some View {
        HStack(spacing: 10) {
            ThreeDots(active: true, level: model.pill == .listening ? model.level : 0).frame(width: 28, height: 20)
            Text(model.pill == .thinking ? (model.live.isEmpty ? "Смотрю на экран…" : model.live)
                                         : (model.live.isEmpty ? "Слушаю…" : model.live))
                .font(.system(size: 14, weight: .medium))
                .foregroundColor(.white)
                .lineLimit(2)
                .truncationMode(.head)
                .frame(maxWidth: 320, alignment: .leading)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(Capsule(style: .continuous).fill(Color.black.opacity(0.9)))
        .overlay(Capsule(style: .continuous).stroke(Color.white.opacity(0.12), lineWidth: 1))
        .fixedSize()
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
    private let pill: NSPanel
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
        let host = NSHostingView(rootView: IslandView(model: model, notch: IslandWindows.currentNotch()))
        host.sizingOptions = [.intrinsicContentSize]
        island.contentView = host

        pill = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 420, height: 60), styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        pill.isOpaque = false
        pill.backgroundColor = .clear
        pill.hasShadow = true
        pill.ignoresMouseEvents = true
        pill.level = .screenSaver
        pill.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenAuxiliary, .ignoresCycle]
        pill.sharingType = .none
        let ph = NSHostingView(rootView: PillView(model: model))
        ph.sizingOptions = [.intrinsicContentSize]
        pill.contentView = ph
    }

    private static func currentNotch() -> IslandGeometry.Notch {
        guard let screen = NSScreen.screens.first else { return IslandGeometry.Notch(exists: false, width: 0, depth: 0) }
        return IslandGeometry.notch(screenWidth: screen.frame.width, safeAreaTop: screen.safeAreaInsets.top,
                                     auxLeft: screen.auxiliaryTopLeftArea, auxRight: screen.auxiliaryTopRightArea)
    }

    /// Refreshes the SwiftUI view's notch (screens don't change mid-run in
    /// practice, but this keeps the view's geometry in sync with place()'s).
    private func refreshNotch() {
        guard let host = island.contentView as? NSHostingView<IslandView> else { return }
        host.rootView = IslandView(model: model, notch: IslandWindows.currentNotch())
    }

    // MARK: the cursor pill (push-to-talk, and ⌥Space while merely listening)

    func showPill() {
        Log.ui.info("пилюля: слушаю")
        model.live = ""
        model.level = 0
        model.pill = .listening
        let m = NSEvent.mouseLocation
        pill.setFrameOrigin(NSPoint(x: m.x + 18, y: m.y - 64))
        resizePill()
        pill.orderFrontRegardless()
    }

    func resizePill() {
        guard let v = pill.contentView else { return }
        v.layoutSubtreeIfNeeded()
        let size = v.fittingSize
        var origin = pill.frame.origin
        if let screen = NSScreen.screens.first?.frame, origin.x + size.width > screen.maxX - 8 {
            origin.x = screen.maxX - size.width - 8
        }
        pill.setFrame(NSRect(origin: origin, size: size), display: true)
    }

    func pillThinking() {
        Log.ui.info("пилюля: думаю")
        model.pill = .thinking
        resizePill()
    }

    func hidePill() {
        if model.pill != .hidden { Log.ui.info("пилюля: скрыта") }
        model.pill = .hidden
        model.level = 0
        pill.orderOut(nil)
    }

    var isOpen: Bool { model.mode != .hidden }

    /// Places the island at the top centre, flush with the screen's top edge
    /// — growing straight down out of the notch with a gentle spring
    /// (задача 45, "пружинная анимация вниз из выреза").
    private func place(animated: Bool) {
        guard let screen = NSScreen.screens.first else { return }
        refreshNotch()
        island.contentView?.layoutSubtreeIfNeeded()
        let fitting = island.contentView?.fittingSize ?? NSSize(width: 260, height: 40)
        let f = screen.frame
        let newFrame = NSRect(x: f.midX - fitting.width / 2, y: f.maxY - fitting.height, width: fitting.width, height: fitting.height)
        guard animated, island.isVisible else {
            island.setFrame(newFrame, display: true)
            return
        }
        NSAnimationContext.runAnimationGroup { ctx in
            ctx.duration = 0.4
            // overshoot-then-settle curve: reads as a soft spring without full CA physics.
            ctx.timingFunction = CAMediaTimingFunction(controlPoints: 0.32, 1.4, 0.6, 1)
            island.animator().setFrame(newFrame, display: true)
        }
    }

    func showInput(listening: Bool) {
        Log.ui.info("остров: input (listening=\(listening, privacy: .public))")
        hideWork?.cancel()
        model.text = ""
        model.hint = ""
        model.listening = listening
        model.mode = .input
        place(animated: true)
        island.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    func stopListeningUI() {
        model.listening = false
        model.level = 0
    }

    func working(_ text: String) {
        Log.ui.info("остров: working — \(text, privacy: .public)")
        hideWork?.cancel()
        stopListeningUI()
        model.status = text
        model.hint = ""
        model.mode = .working
        place(animated: true)
        island.orderFrontRegardless()
        if island.isKeyWindow { island.resignKey() }
    }

    /// Shows the confirm step in the island and waits for the person's tap
    /// (Продолжить/Стоп) — задача 45: a dangerous step asks right there,
    /// never a blocking system alert.
    func confirm(_ text: String) async -> Bool {
        Log.ui.info("остров: confirm — \(text, privacy: .public)")
        hideWork?.cancel()
        stopListeningUI()
        model.status = text
        model.hint = ""
        model.mode = .confirm
        place(animated: true)
        island.orderFrontRegardless()
        NSApp.activate(ignoringOtherApps: true)
        return await withCheckedContinuation { cont in
            model.onConfirm = { ok in cont.resume(returning: ok) }
        }
    }

    func answer(_ text: String, hint: String = "", seconds: Double = 9) {
        Log.ui.info("остров: answer — \(text, privacy: .public)")
        hideWork?.cancel()
        stopListeningUI()
        model.status = text
        model.hint = hint
        model.mode = .answer
        place(animated: true)
        island.orderFrontRegardless()
        let work = DispatchWorkItem { [weak self] in self?.hide() }
        hideWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds, execute: work)
    }

    func hide() {
        if model.mode != .hidden { Log.ui.info("остров: hidden") }
        hideWork?.cancel()
        stopListeningUI()
        model.onConfirm = nil
        model.mode = .hidden
        place(animated: true)
        island.orderOut(nil)
    }
}
