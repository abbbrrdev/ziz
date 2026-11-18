import CoreGraphics

// Pure geometry for the notch island (задача 45) — kept free of AppKit/NSScreen
// so it's unit-testable without a real display. The call site (Island.swift)
// reads NSScreen.safeAreaInsets.top/auxiliaryTopLeftArea/auxiliaryTopRightArea
// and hands plain numbers/rects in here.
enum IslandGeometry {
    /// Where the physical notch is, in the screen's own point space — or
    /// "no notch" on an external monitor / an older MacBook.
    struct Notch: Equatable {
        var exists: Bool
        var width: CGFloat // points
        var depth: CGFloat // points, how far the unusable strip reaches down from the screen's top edge
    }

    struct Size: Equatable {
        var width: CGFloat
        var height: CGFloat
    }

    /// auxLeft/auxRight mirror NSScreen's auxiliaryTopLeftArea/auxiliaryTopRightArea
    /// (nil on a display with no notch); safeAreaTop mirrors safeAreaInsets.top.
    static func notch(screenWidth: CGFloat, safeAreaTop: CGFloat, auxLeft: CGRect?, auxRight: CGRect?) -> Notch {
        guard safeAreaTop > 0, let l = auxLeft, let r = auxRight, r.minX > l.maxX, r.minX <= screenWidth else {
            return Notch(exists: false, width: 0, depth: 0)
        }
        return Notch(exists: true, width: r.minX - l.maxX, depth: safeAreaTop)
    }

    /// The compact shape: a couple of small "ears" flanking the notch (or, with
    /// no notch, a small plain pill) — just wide/tall enough for the three-dot
    /// accent, never under the notch itself.
    static func compact(notch: Notch, margin: CGFloat = 30, minWidth: CGFloat = 170, minHeight: CGFloat = 30) -> Size {
        guard notch.exists else { return Size(width: minWidth, height: minHeight) }
        return Size(width: notch.width + 2 * margin, height: max(notch.depth, minHeight))
    }

    /// The expanded shape's width: fits contentWidth, never narrower than the
    /// notch plus a little breathing room either side, capped so the island
    /// never spans the whole screen.
    static func expandedWidth(notch: Notch, contentWidth: CGFloat, minWidth: CGFloat = 300, maxWidth: CGFloat = 480) -> CGFloat {
        min(maxWidth, max(minWidth, max(contentWidth, notch.width + 90)))
    }
}
