package docread

import (
	"os"
	"strings"
	"testing"
)

// Задача 46, доводка п.1: golden tests against the real fixtures in
// docs/tasks/46-fixtures/ — a real Kazakhstani счёт на оплату (CID-font,
// ToUnicode-CMap PDF) and a real служебная записка образец (a tagged/
// accessible PDF, one character per Tj call grouped by BDC/EMC marked
// content — see pdf_cmap.go/textOperators in internal/statements). These
// two fixtures are exactly what exposed and drove the PDF-extraction
// rewrite this round; a regression here means real documents break again.
const fixturesDir = "../../../docs/tasks/46-fixtures/"

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(fixturesDir + name)
	if err != nil {
		t.Fatalf("missing fixture %s (see docs/tasks/46-fixtures/README.md): %v", name, err)
	}
	return data
}

func TestExtractTextGoldenInvoiceFixture(t *testing.T) {
	text, err := ExtractText(readFixture(t, "invoice-1-13851.pdf"), "invoice-1-13851.pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Счет на оплату № 1-13851",
		`Ф-л Товарищества с ограниченной ответственностью «Картриджная Компания  CLA» в г. Астана`,
		`ТОО "SPM-25"`,
		"Регенерация картриджа НР 106",
		"4 500,00",
		"22 500,00",
		"В т.ч. НДС (16%):",
		"3 103,45",
		"Двадцать две тысячи пятьсот теңге 00 тиын",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in extracted text:\n%s", want, text)
		}
	}
}

func TestExtractTextGoldenMemoFixture(t *testing.T) {
	text, err := ExtractText(readFixture(t, "memo-example.pdf"), "memo-example.pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Заместителю директора",
		"ТОО «БОТЕСТАМЫР»",
		"Керейбаеву",
		"Служебная записка",
		"Итого:",
		"Байгурманова",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in extracted text:\n%s", want, text)
		}
	}
}
