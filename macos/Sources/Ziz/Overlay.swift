import AppKit

/// A ring on the screen where Ziz is about to click, so the person can
/// follow what happens. Transparent, click-through, never in screenshots.
@MainActor
final class Overlay {
    private let window: NSWindow
    private let view: RingView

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
        view = RingView(frame: NSRect(origin: .zero, size: frame.size))
        window.contentView = view
    }

    /// Marks where the next action happens (top-left screen coordinates).
    func mark(_ p: CGPoint) {
        view.ring = CGPoint(x: p.x, y: window.frame.height - p.y)
        view.needsDisplay = true
        window.orderFrontRegardless()
    }

    func hide() {
        view.ring = nil
        window.orderOut(nil)
    }
}

private final class RingView: NSView {
    var ring: CGPoint?

    override func draw(_ dirtyRect: NSRect) {
        NSColor.clear.setFill()
        dirtyRect.fill()
        guard let p = ring else { return }
        let r: CGFloat = 22
        let circle = NSBezierPath(ovalIn: NSRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r))
        NSColor(white: 1, alpha: 0.95).setStroke()
        circle.lineWidth = 5
        circle.stroke()
        NSColor(white: 0.08, alpha: 0.95).setStroke()
        circle.lineWidth = 2.5
        circle.stroke()
    }
}
