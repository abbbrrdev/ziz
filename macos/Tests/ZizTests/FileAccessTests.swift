import XCTest
@testable import Ziz

// Задача 46 (документы по образцу): FileAccess's fuzzy-match tiering must
// agree with windows/clientnativejobs.go's — these are the pure, no-
// filesystem parts that can be tested without touching real folders.
final class FileAccessTests: XCTestCase {
    func testExactMatchIgnoringCaseAndExtension() {
        XCTAssertEqual(FileAccess.tier(query: "служебка пример", candidateNormalized: FileAccess.normalize("Служебка Пример.docx")), 3)
    }

    func testSubstringMatchEitherDirection() {
        XCTAssertEqual(FileAccess.tier(query: "счёт", candidateNormalized: FileAccess.normalize("Счёт на оплату №145.pdf")), 2)
        XCTAssertEqual(FileAccess.tier(query: "счёт на оплату №145 от компании", candidateNormalized: FileAccess.normalize("Счёт на оплату №145.pdf")), 2)
    }

    func testWordOverlapIsAWeakerTierThanSubstring() {
        let t = FileAccess.tier(query: "пример отчёта служебка", candidateNormalized: FileAccess.normalize("Служебка пример.docx"))
        XCTAssertEqual(t, 1)
    }

    func testUnrelatedNameDoesNotMatch() {
        XCTAssertEqual(FileAccess.tier(query: "служебка пример", candidateNormalized: FileAccess.normalize("Отпуск 2026.pdf")), 0)
    }

    func testNormalizeStripsExtensionPunctuationAndCase() {
        XCTAssertEqual(FileAccess.normalize("Служебка_пример.DOCX"), "служебка пример")
    }

    func testNormalizeFoldsYo() {
        XCTAssertEqual(FileAccess.normalize("Счёт на оплату.pdf"), "счет на оплату")
    }

    // задача 46 доводка round 2 п.4: speech recognition garbles file names
    // — a hyphen for a space, and ё dropped.
    func testTierHandlesSpeechRecognitionGarbling() {
        XCTAssertEqual(FileAccess.tier(query: "служебка-пример", candidateNormalized: FileAccess.normalize("Служебка пример.docx")), 3)
        XCTAssertEqual(FileAccess.tier(query: "счет на оплату", candidateNormalized: FileAccess.normalize("Счёт на оплату.pdf")), 3)
    }

    // задача 46 доводка п.6: write_file must never overwrite an existing
    // file — it should fall back to "name (2).ext", then "(3)", etc.
    func testUniqueDestinationAppendsCounterInsteadOfOverwriting() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }

        let first = FileAccess.uniqueDestination(dir: dir, name: "Служебка.docx")
        XCTAssertEqual(first.lastPathComponent, "Служебка.docx")
        try Data("1".utf8).write(to: first)

        let second = FileAccess.uniqueDestination(dir: dir, name: "Служебка.docx")
        XCTAssertEqual(second.lastPathComponent, "Служебка (2).docx")
        try Data("2".utf8).write(to: second)

        let third = FileAccess.uniqueDestination(dir: dir, name: "Служебка.docx")
        XCTAssertEqual(third.lastPathComponent, "Служебка (3).docx")
    }
}
