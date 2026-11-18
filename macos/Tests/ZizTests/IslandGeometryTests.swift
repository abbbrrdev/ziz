import XCTest
@testable import Ziz

final class IslandGeometryTests: XCTestCase {
    func testNotchDetectedFromAuxiliaryAreas() {
        // a 14"/16" MacBook: ~1470pt wide, aux areas flank a ~190pt notch
        let n = IslandGeometry.notch(screenWidth: 1470, safeAreaTop: 32,
                                      auxLeft: CGRect(x: 0, y: 876, width: 640, height: 32),
                                      auxRight: CGRect(x: 830, y: 876, width: 640, height: 32))
        XCTAssertTrue(n.exists)
        XCTAssertEqual(n.width, 190)
        XCTAssertEqual(n.depth, 32)
    }

    func testNoNotchOnExternalMonitor() {
        let n = IslandGeometry.notch(screenWidth: 2560, safeAreaTop: 0, auxLeft: nil, auxRight: nil)
        XCTAssertFalse(n.exists)
        XCTAssertEqual(n.width, 0)
        XCTAssertEqual(n.depth, 0)
    }

    func testNoNotchWhenAuxiliaryAreasAreMissingOrInverted() {
        // safeAreaTop alone (e.g. a stray non-zero menu bar height) isn't enough
        XCTAssertFalse(IslandGeometry.notch(screenWidth: 1470, safeAreaTop: 32, auxLeft: nil, auxRight: nil).exists)
        // malformed/overlapping aux rects must not be read as a notch
        let bad = IslandGeometry.notch(screenWidth: 1470, safeAreaTop: 32,
                                        auxLeft: CGRect(x: 0, y: 0, width: 900, height: 32),
                                        auxRight: CGRect(x: 800, y: 0, width: 640, height: 32))
        XCTAssertFalse(bad.exists)
    }

    func testCompactSizeHugsTheNotchWithoutWideningMuch() {
        let notch = IslandGeometry.Notch(exists: true, width: 190, depth: 32)
        let size = IslandGeometry.compact(notch: notch)
        XCTAssertEqual(size.width, 190 + 60) // default margin 30pt each side
        XCTAssertEqual(size.height, 32)
    }

    func testCompactSizeFallsBackToAPlainPillWithoutANotch() {
        let size = IslandGeometry.compact(notch: IslandGeometry.Notch(exists: false, width: 0, depth: 0))
        XCTAssertEqual(size.width, 170)
        XCTAssertEqual(size.height, 30)
    }

    func testExpandedWidthFitsContentWithinBounds() {
        let notch = IslandGeometry.Notch(exists: true, width: 190, depth: 32)
        XCTAssertEqual(IslandGeometry.expandedWidth(notch: notch, contentWidth: 200), 300) // clamped up to minWidth
        XCTAssertEqual(IslandGeometry.expandedWidth(notch: notch, contentWidth: 400), 400)
        XCTAssertEqual(IslandGeometry.expandedWidth(notch: notch, contentWidth: 900), 480) // clamped down to maxWidth
    }
}
