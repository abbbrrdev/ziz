import AppKit

/// A transparent, click-through layer over the main screen, never in screenshots:
///   - a ring where Ziz is about to click (when it works itself);
///   - a pointer that flies from the mouse to an element and shows a label
///     (when Ziz teaches: «вот эта кнопка»).
@MainActor
final class Overlay {
    private let window: NSWindow
    private let view: OverlayView
    private var timer: Timer?
    private var hideWork: DispatchWorkItem?

    init() {
        let frame = NSScreen.screens.first?.frame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        window = NSWindow(contentRect: frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isOpaque = false
        window.backgroundColor = .clear
        window.hasShadow = false
        window.ignoresMouseEvents = true
        window.level = .screenSaver
        window.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenAuxiliary, .ignoresCycle]
        window.sharingType = .none
        view = OverlayView(frame: NSRect(origin: .zero, size: frame.size))
        window.contentView = view
    }

    private var height: CGFloat { window.frame.height }

    /// Marks where the next click happens (top-left screen coordinates).
    func mark(_ p: CGPoint) {
        hideWork?.cancel()
        view.ring = CGPoint(x: p.x, y: height - p.y)
        view.needsDisplay = true
        window.orderFrontRegardless()
    }

    /// Flies the pointer from the mouse to p (top-left screen coordinates) and keeps it there a while.
    func point(at p: CGPoint, label: String, seconds: Double = 8) {
        hideWork?.cancel()
        timer?.invalidate()
        let mouse = NSEvent.mouseLocation // bottom-left, global; main screen origin is 0,0
        let start = CGPoint(x: mouse.x, y: mouse.y)
        let end = CGPoint(x: p.x, y: height - p.y)
        // control point: lift the arc above the straight line
        let mid = CGPoint(x: (start.x + end.x) / 2, y: max(start.y, end.y) + min(220, abs(end.x - start.x) * 0.35 + 60))
        view.ring = nil
        view.label = label
        view.pointer = start
        view.labelAlpha = 0
        window.orderFrontRegardless()

        let began = Date()
        let duration = 0.75
        timer = Timer.scheduledTimer(withTimeInterval: 1.0 / 60, repeats: true) { [weak self] t in
            Task { @MainActor in
                guard let self else { t.invalidate(); return }
                let raw: Double = min(1, Date().timeIntervalSince(began) / duration)
                let k = CGFloat(1 - pow(1 - raw, 3)) // ease-out
                let a = (1 - k) * (1 - k)
                let b = 2 * (1 - k) * k
                let c = k * k
                self.view.pointer = CGPoint(x: a * start.x + b * mid.x + c * end.x, y: a * start.y + b * mid.y + c * end.y)
                self.view.labelAlpha = raw > 0.8 ? CGFloat((raw - 0.8) / 0.2) : 0
                // a little bounce once it arrives
                if raw >= 1 {
                    let after: Double = Date().timeIntervalSince(began) - duration
                    self.view.bounce = after < 0.6 ? CGFloat(sin(after * .pi * 5) * 6 * (1 - after / 0.6)) : 0
                    if after > 0.6 { t.invalidate() }
                }
                self.view.needsDisplay = true
            }
        }
        let work = DispatchWorkItem { [weak self] in self?.hide() }
        hideWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds, execute: work)
    }

    func hide() {
        timer?.invalidate()
        view.ring = nil
        view.pointer = nil
        window.orderOut(nil)
    }
}

private final class OverlayView: NSView {
    var ring: CGPoint?
    var pointer: CGPoint?
    var label = ""
    var labelAlpha: CGFloat = 0
    var bounce: CGFloat = 0

    override func draw(_ dirtyRect: NSRect) {
        NSColor.clear.setFill()
        dirtyRect.fill()

        if let p = ring {
            let r: CGFloat = 22
            let circle = NSBezierPath(ovalIn: NSRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r))
            NSColor(white: 1, alpha: 0.95).setStroke()
            circle.lineWidth = 5
            circle.stroke()
            NSColor(white: 0.08, alpha: 0.95).setStroke()
            circle.lineWidth = 2.5
            circle.stroke()
        }

        guard let tip = pointer.map({ CGPoint(x: $0.x, y: $0.y + bounce) }) else { return }
        // the pointer: a black arrow with a white edge, tip exactly at the target
        let arrow = NSBezierPath()
        arrow.move(to: tip)
        arrow.line(to: CGPoint(x: tip.x + 7, y: tip.y - 26))
        arrow.line(to: CGPoint(x: tip.x + 12, y: tip.y - 17))
        arrow.line(to: CGPoint(x: tip.x + 24, y: tip.y - 14))
        arrow.close()
        NSColor.black.setFill()
        arrow.fill()
        NSColor.white.setStroke()
        arrow.lineWidth = 2
        arrow.stroke()

        guard !label.isEmpty, labelAlpha > 0 else { return }
        let attrs: [NSAttributedString.Key: Any] = [
            .font: NSFont.systemFont(ofSize: 14, weight: .semibold),
            .foregroundColor: NSColor.white.withAlphaComponent(labelAlpha),
        ]
        let size = (label as NSString).size(withAttributes: attrs)
        var box = NSRect(x: tip.x + 22, y: tip.y - 46, width: size.width + 20, height: size.height + 10)
        if box.maxX > bounds.maxX - 8 { box.origin.x = tip.x - box.width - 10 } // keep it on screen
        if box.minY < 8 { box.origin.y = tip.y + 12 }
        let pill = NSBezierPath(roundedRect: box, xRadius: box.height / 2, yRadius: box.height / 2)
        NSColor.black.withAlphaComponent(0.88 * labelAlpha).setFill()
        pill.fill()
        (label as NSString).draw(at: CGPoint(x: box.minX + 10, y: box.minY + 5), withAttributes: attrs)
    }
}
