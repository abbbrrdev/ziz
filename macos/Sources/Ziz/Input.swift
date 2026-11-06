import AppKit
import CoreGraphics

/// Mouse and keyboard through CGEvent (needs the Accessibility permission).
/// Coordinates are in screenshot space = main display points, origin top-left,
/// which is exactly what CGEvent uses.
@MainActor
enum Input {
    private static let source = CGEventSource(stateID: .hidSystemState)

    static func perform(_ a: Action, overlay: Overlay) async throws {
        switch a.type {
        case "click":
            let p = try point(a)
            overlay.mark(p)
            try await click(p, button: a.button ?? "left", count: 1, modifiers: flags(a.keys ?? []))
        case "double_click":
            let p = try point(a)
            overlay.mark(p)
            try await click(p, button: a.button ?? "left", count: 2, modifiers: [])
        case "move":
            let p = try point(a)
            overlay.mark(p)
            move(p)
        case "drag":
            guard let path = a.path, let first = path.first else { throw ServerError(message: "drag без пути") }
            let start = CGPoint(x: first.x, y: first.y)
            overlay.mark(start)
            move(start)
            post(mouse: .leftMouseDown, at: start, button: .left)
            for p in path.dropFirst() {
                try await Task.sleep(nanoseconds: 30_000_000)
                let cp = CGPoint(x: p.x, y: p.y)
                post(mouse: .leftMouseDragged, at: cp, button: .left)
                overlay.mark(cp)
            }
            let last = path.last.map { CGPoint(x: $0.x, y: $0.y) } ?? start
            post(mouse: .leftMouseUp, at: last, button: .left)
        case "scroll":
            if let x = a.x, let y = a.y {
                let p = CGPoint(x: x, y: y)
                overlay.mark(p)
                move(p)
            }
            // the model: positive scroll_y = down; CGEvent: positive wheel = up
            let dy = Int32(-(a.scroll_y ?? 0))
            let dx = Int32(-(a.scroll_x ?? 0))
            let e = CGEvent(scrollWheelEvent2Source: source, units: .pixel, wheelCount: 2, wheel1: dy, wheel2: dx, wheel3: 0)
            e?.post(tap: .cghidEventTap)
        case "keypress":
            try keypress(a.keys ?? [])
        case "type":
            try await type(a.text ?? "")
        case "wait":
            try await Task.sleep(nanoseconds: 1_000_000_000)
        case "screenshot":
            break
        default:
            throw ServerError(message: "неизвестное действие \(a.type)")
        }
    }

    private static func point(_ a: Action) throws -> CGPoint {
        guard let x = a.x, let y = a.y else { throw ServerError(message: "\(a.type) без координат") }
        return CGPoint(x: x, y: y)
    }

    private static func move(_ p: CGPoint) {
        post(mouse: .mouseMoved, at: p, button: .left)
    }

    private static func post(mouse type: CGEventType, at p: CGPoint, button: CGMouseButton, clicks: Int64 = 1, flags: CGEventFlags = []) {
        guard let e = CGEvent(mouseEventSource: source, mouseType: type, mouseCursorPosition: p, mouseButton: button) else { return }
        e.setIntegerValueField(.mouseEventClickState, value: clicks)
        if !flags.isEmpty { e.flags = flags }
        e.post(tap: .cghidEventTap)
    }

    private static func click(_ p: CGPoint, button: String, count: Int, modifiers: CGEventFlags) async throws {
        let (down, up, btn): (CGEventType, CGEventType, CGMouseButton) = {
            switch button.lowercased() {
            case "right": return (.rightMouseDown, .rightMouseUp, .right)
            case "middle", "wheel": return (.otherMouseDown, .otherMouseUp, .center)
            default: return (.leftMouseDown, .leftMouseUp, .left)
            }
        }()
        move(p)
        try await Task.sleep(nanoseconds: 60_000_000)
        for n in 1...max(count, 1) {
            post(mouse: down, at: p, button: btn, clicks: Int64(n), flags: modifiers)
            post(mouse: up, at: p, button: btn, clicks: Int64(n), flags: modifiers)
            if n < count { try await Task.sleep(nanoseconds: 80_000_000) }
        }
    }

    private static func type(_ text: String) async throws {
        // newlines as Return so forms and chats behave
        for (i, line) in text.components(separatedBy: "\n").enumerated() {
            if i > 0 { try keypress(["ENTER"]) }
            var units = Array(line.utf16)
            while !units.isEmpty {
                let chunk = Array(units.prefix(16))
                units.removeFirst(chunk.count)
                for down in [true, false] {
                    guard let e = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: down) else { continue }
                    e.flags = []
                    chunk.withUnsafeBufferPointer { e.keyboardSetUnicodeString(stringLength: chunk.count, unicodeString: $0.baseAddress) }
                    e.post(tap: .cghidEventTap)
                }
                try await Task.sleep(nanoseconds: 12_000_000)
            }
        }
    }

    private static func keypress(_ keys: [String]) throws {
        let mods = flags(keys)
        let main = keys.filter { modifierFlag($0) == nil }
        if main.isEmpty { // just a modifier (e.g. "SHIFT")
            return
        }
        for name in main {
            guard let code = keyCode(name) else { throw ServerError(message: "неизвестная клавиша \(name)") }
            for down in [true, false] {
                guard let e = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: down) else { continue }
                e.flags = mods
                e.post(tap: .cghidEventTap)
            }
        }
    }

    private static func flags(_ keys: [String]) -> CGEventFlags {
        var f: CGEventFlags = []
        for k in keys { if let m = modifierFlag(k) { f.insert(m) } }
        return f
    }

    private static func modifierFlag(_ k: String) -> CGEventFlags? {
        switch k.uppercased() {
        case "CMD", "COMMAND", "META", "SUPER", "WIN": return .maskCommand
        case "CTRL", "CONTROL": return .maskControl
        case "ALT", "OPTION", "OPT": return .maskAlternate
        case "SHIFT": return .maskShift
        case "FN": return .maskSecondaryFn
        default: return nil
        }
    }

    private static let named: [String: CGKeyCode] = [
        "ENTER": 36, "RETURN": 36, "TAB": 48, "SPACE": 49, " ": 49, "BACKSPACE": 51, "ESC": 53, "ESCAPE": 53,
        "DELETE": 117, "DEL": 117, "LEFT": 123, "ARROWLEFT": 123, "RIGHT": 124, "ARROWRIGHT": 124,
        "DOWN": 125, "ARROWDOWN": 125, "UP": 126, "ARROWUP": 126, "HOME": 115, "END": 119,
        "PAGEUP": 116, "PAGEDOWN": 121, "F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97,
        "F7": 98, "F8": 100, "F9": 101, "F10": 109, "F11": 103, "F12": 111,
    ]

    // ANSI layout virtual key codes
    private static let chars: [Character: CGKeyCode] = [
        "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9, "b": 11, "q": 12,
        "w": 13, "e": 14, "r": 15, "y": 16, "t": 17, "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23,
        "=": 24, "9": 25, "7": 26, "-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34,
        "p": 35, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42, ",": 43, "/": 44, "n": 45, "m": 46,
        ".": 47, "`": 50,
    ]

    private static func keyCode(_ name: String) -> CGKeyCode? {
        if let c = named[name.uppercased()] { return c }
        if name.count == 1, let ch = name.lowercased().first { return chars[ch] }
        return nil
    }
}
