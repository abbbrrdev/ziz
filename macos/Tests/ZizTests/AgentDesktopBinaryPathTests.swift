import XCTest
@testable import Ziz

final class AgentDesktopBinaryPathTests: XCTestCase {
    func testPrefersBundledBinary() {
        let got = AgentDesktop.pickBinaryPath(
            bundled: "/App.app/Contents/Resources/agent-desktop",
            searchPaths: ["/opt/homebrew/bin"],
            pathEnv: "/usr/bin",
            isExecutable: { $0 == "/App.app/Contents/Resources/agent-desktop" || $0 == "/opt/homebrew/bin/agent-desktop" }
        )
        XCTAssertEqual(got, "/App.app/Contents/Resources/agent-desktop")
    }

    func testFallsBackToSearchPathsWhenNotBundled() {
        let got = AgentDesktop.pickBinaryPath(
            bundled: "/App.app/Contents/Resources/agent-desktop", // present but not executable
            searchPaths: ["/opt/homebrew/bin", "/usr/local/bin"],
            pathEnv: "/usr/bin",
            isExecutable: { $0 == "/usr/local/bin/agent-desktop" }
        )
        XCTAssertEqual(got, "/usr/local/bin/agent-desktop")
    }

    func testFallsBackToPathEnvLast() {
        let got = AgentDesktop.pickBinaryPath(
            bundled: nil,
            searchPaths: ["/opt/homebrew/bin", "/usr/local/bin"],
            pathEnv: "/usr/bin:/custom/tools",
            isExecutable: { $0 == "/custom/tools/agent-desktop" }
        )
        XCTAssertEqual(got, "/custom/tools/agent-desktop")
    }

    func testNilWhenNowhereFound() {
        let got = AgentDesktop.pickBinaryPath(bundled: nil, searchPaths: ["/opt/homebrew/bin"], pathEnv: "/usr/bin", isExecutable: { _ in false })
        XCTAssertNil(got)
    }
}
