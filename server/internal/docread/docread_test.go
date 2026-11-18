package docread

import (
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/docgen"
)

// TestExtractDocxTextRoundTripsThroughRealDocx builds an actual .docx with
// internal/docgen (задача 30's writer) and verifies ExtractText reads its
// paragraphs back — a real OOXML file, not a hand-rolled fake.
func TestExtractDocxTextRoundTripsThroughRealDocx(t *testing.T) {
	spec := docgen.DocxSpec{Blocks: []docgen.Block{
		{Type: docgen.BlockHeading, Level: 1, Text: "СЛУЖЕБНАЯ ЗАПИСКА"},
		{Type: docgen.BlockParagraph, Text: "Прошу организовать регенерацию картриджей HP 106."},
		{Type: docgen.BlockParagraph, Text: "Сумма к оплате: 22 500 тенге."},
	}}
	data, err := docgen.RenderDocx(spec, "Служебка пример")
	if err != nil {
		t.Fatal(err)
	}
	text, err := ExtractText(data, "Служебка пример.docx")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"СЛУЖЕБНАЯ ЗАПИСКА", "регенерацию картриджей", "22 500 тенге"} {
		if !strings.Contains(text, want) {
			t.Errorf("extracted text missing %q, got: %q", want, text)
		}
	}
}

func TestExtractTextTXT(t *testing.T) {
	text, err := ExtractText([]byte("просто текстовый файл"), "заметка.txt")
	if err != nil || text != "просто текстовый файл" {
		t.Fatalf("text=%q err=%v", text, err)
	}
}

func TestExtractTextUnsupportedExtension(t *testing.T) {
	if _, err := ExtractText([]byte("x"), "картинка.png"); err == nil {
		t.Fatal("expected an error for an unsupported extension")
	}
}

func TestExtractDocxTextRejectsNonDocx(t *testing.T) {
	if _, err := ExtractText([]byte("not a zip at all"), "файл.docx"); err == nil {
		t.Fatal("expected an error for data that isn't a real .docx")
	}
}
