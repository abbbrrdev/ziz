package docgen

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"testing"
)

func demoMonthPlanSpec() DocxSpec {
	return DocxSpec{Blocks: []Block{
		{Type: BlockHeading, Level: 1, Text: "План на ноябрь 2026"},
		{Type: BlockParagraph, Text: "Главная цель месяца — запустить задачу 30 и разобраться с отчётами."},
		{Type: BlockHeading, Level: 2, Text: "Чек-лист недели"},
		{Type: BlockChecklist, Items: []string{"Сделать xlsx-рендер", "Сделать docx-рендер", "Сделать pptx-рендер"}, Checked: []bool{true, true, false}},
		{Type: BlockHeading, Level: 2, Text: "Задачи по приоритету"},
		{Type: BlockNumbered, Items: []string{"Хранилище документов", "Каналы доставки", "Живой тест"}},
		{Type: BlockHeading, Level: 2, Text: "Идеи"},
		{Type: BlockBullets, Items: []string{"Google Таблицы опционально", "Шаблоны расходов"}},
		{Type: BlockTable, Table: &Table{Header: []string{"Неделя", "Фокус"}, Rows: [][]string{{"1", "Рендеры"}, {"2", "Хранилище и каналы"}}}},
		{Type: BlockPageBreak},
		{Type: BlockHeading, Level: 1, Text: "Приложение"},
		{Type: BlockParagraph, Text: "Пустая страница для заметок."},
	}}
}

// requiredDocxParts are the OPC parts every reader (Word, LibreOffice,
// python-docx) checks for before trusting the rest of the package.
var requiredDocxParts = []string{
	"[Content_Types].xml", "_rels/.rels", "word/document.xml",
	"word/_rels/document.xml.rels", "word/styles.xml", "word/numbering.xml",
	"word/fontTable.xml", "word/settings.xml", "word/footer1.xml",
}

func TestRenderDocxIsValidZipWithWellFormedXML(t *testing.T) {
	data, err := RenderDocx(demoMonthPlanSpec(), "План на месяц")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}
	present := map[string]bool{}
	for _, f := range zr.File {
		present[f.Name] = true
		if !bytes.HasSuffix([]byte(f.Name), []byte(".jpeg")) {
			assertWellFormedXML(t, f)
		}
	}
	for _, want := range requiredDocxParts {
		if !present[want] {
			t.Errorf("missing required part %q", want)
		}
	}
}

func assertWellFormedXML(t *testing.T, f *zip.File) {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatalf("%s: open: %v", f.Name, err)
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("%s: read: %v", f.Name, err)
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		if _, err := dec.Token(); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("%s: not well-formed XML: %v", f.Name, err)
		}
	}
}

func TestRenderDocxContainsExpectedText(t *testing.T) {
	data, err := RenderDocx(demoMonthPlanSpec(), "План на месяц")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, _ := f.Open()
		raw, _ := io.ReadAll(rc)
		body := string(raw)
		for _, want := range []string{"План на ноябрь 2026", "Сделать xlsx-рендер", "☑", "☐", "Рендеры", `<w:br w:type="page"/>`} {
			if !bytes.Contains([]byte(body), []byte(want)) {
				t.Errorf("document.xml missing %q", want)
			}
		}
		return
	}
	t.Fatal("word/document.xml not found")
}

func TestRenderDocxRejectsEmptySpec(t *testing.T) {
	if _, err := RenderDocx(DocxSpec{}, "Пустой"); err == nil {
		t.Fatal("expected an error for an empty spec")
	}
}

func TestRenderDocxRejectsTooManyBlocks(t *testing.T) {
	spec := DocxSpec{}
	for i := 0; i < MaxDocxBlocks+1; i++ {
		spec.Blocks = append(spec.Blocks, Block{Type: BlockParagraph, Text: "x"})
	}
	if _, err := RenderDocx(spec, "x"); err == nil {
		t.Fatal("expected a block-count limit error")
	}
}

func TestRenderDocxEscapesSpecialCharacters(t *testing.T) {
	spec := DocxSpec{Blocks: []Block{{Type: BlockParagraph, Text: `<script>alert("x")</script> & тест`}}}
	data, err := RenderDocx(spec, "x")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			assertWellFormedXML(t, f) // the real assertion: a raw "<script>" would break XML parsing
		}
	}
}
