package docgen

import (
	"strings"
	"testing"
)

// задача 46 п.5: cloning a .docx template's own paragraph formatting into
// a new document with different text — built against docgen's own
// RenderDocx output since no real .docx template fixture exists yet (both
// of the task's real fixtures are PDFs).
func TestCloneDocxStylePreservesAlignmentAndStyle(t *testing.T) {
	template, err := RenderDocx(DocxSpec{Blocks: []Block{
		{Type: BlockParagraph, Text: "ШАПКА", Align: "right"},
		{Type: BlockHeading, Level: 1, Text: "ЗАГОЛОВОК"},
		{Type: BlockParagraph, Text: "Тело 1"},
		{Type: BlockParagraph, Text: "Тело 2"},
	}}, "Образец")
	if err != nil {
		t.Fatal(err)
	}

	styles, err := ExtractDocxParagraphStyles(template)
	if err != nil {
		t.Fatal(err)
	}
	if len(styles) != 4 {
		t.Fatalf("len(styles) = %d, want 4", len(styles))
	}

	texts := []string{"НОВАЯ ШАПКА", "НОВЫЙ ЗАГОЛОВОК", "Новое тело 1", "Новое тело 2", "Лишний абзац"}
	cloned, err := CloneDocxStyle(template, styles, texts)
	if err != nil {
		t.Fatal(err)
	}

	docXML, err := readDocxPart(cloned, "word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	paras := docxParagraphRe.FindAllString(string(docXML), -1)
	if len(paras) != 5 {
		t.Fatalf("got %d paragraphs, want 5 (one extra reusing the last style): %s", len(paras), docXML)
	}
	if !strings.Contains(paras[0], "НОВАЯ ШАПКА") || !strings.Contains(paras[0], `w:jc w:val="right"`) {
		t.Fatalf("paragraph 0 (header) = %q, want the new text with the cloned right alignment", paras[0])
	}
	if !strings.Contains(paras[1], "НОВЫЙ ЗАГОЛОВОК") || !strings.Contains(paras[1], `w:pStyle w:val="Heading1"`) {
		t.Fatalf("paragraph 1 (heading) = %q, want the new text with the cloned heading style", paras[1])
	}
	if !strings.Contains(paras[4], "Лишний абзац") {
		t.Fatalf("paragraph 4 (extra, reusing the last template paragraph's style) = %q", paras[4])
	}

	templateStyles, err := readDocxPart(template, "word/styles.xml")
	if err != nil {
		t.Fatal(err)
	}
	clonedStyles, err := readDocxPart(cloned, "word/styles.xml")
	if err != nil {
		t.Fatal(err)
	}
	if string(templateStyles) != string(clonedStyles) {
		t.Fatal("word/styles.xml must carry over from the template unchanged")
	}
}

func TestCloneDocxStyleRejectsEmptyText(t *testing.T) {
	template, err := RenderDocx(DocxSpec{Blocks: []Block{{Type: BlockParagraph, Text: "x"}}}, "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CloneDocxStyle(template, nil, nil); err == nil {
		t.Fatal("want an error for no text to write")
	}
}
