package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/docgen"
)

// docxDocumentXML extracts word/document.xml so tests can grep its actual
// (uncompressed) markup rather than the zip's deflated bytes.
func docxDocumentXML(t *testing.T, docxBytes []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		t.Fatalf("not a valid docx zip: %v", err)
	}
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	t.Fatal("docx has no word/document.xml")
	return nil
}

type fakeDesktopLLM struct {
	resp *claude.Response
	err  error
	req  claude.Request
}

func (f *fakeDesktopLLM) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	f.req = req
	return f.resp, f.err
}

// TestTemplateDocGeneratorParsesSnakeCaseFields guards against the exact
// bug found twice already this session (задача "desktop ux" rounds 3/4):
// a struct with no json tags silently fails to bind the model's
// snake_case tool_use fields.
func TestTemplateDocGeneratorParsesSnakeCaseFields(t *testing.T) {
	args, _ := json.Marshal(map[string]any{
		"title": "Служебная записка", "header_right": "Директору", "heading": "СЛУЖЕБНАЯ ЗАПИСКА",
		"body": []string{"Прошу организовать регенерацию."}, "signature_left": "Исполнитель",
		"signature_right": "12.11.2026", "template_organization": "ТОО Ромашка", "total_amount": 22500.0,
	})
	llm := &fakeDesktopLLM{resp: &claude.Response{Content: []claude.Block{
		{Type: "tool_use", Name: "generate_doc", Input: args},
	}}}
	g := &templateDocGenerator{llm: llm, model: "test-model"}
	got, err := g.Generate(context.Background(), "текст образца", map[string]any{"total": 22500.0})
	if err != nil {
		t.Fatal(err)
	}
	want := desktop.GeneratedDoc{
		Title: "Служебная записка", HeaderRight: "Директору", Heading: "СЛУЖЕБНАЯ ЗАПИСКА",
		Body: []string{"Прошу организовать регенерацию."}, SignatureLeft: "Исполнитель",
		SignatureRight: "12.11.2026", TemplateOrganization: "ТОО Ромашка", TotalAmount: 22500,
	}
	if got.Title != want.Title || got.HeaderRight != want.HeaderRight || got.Heading != want.Heading ||
		got.SignatureLeft != want.SignatureLeft || got.SignatureRight != want.SignatureRight ||
		got.TemplateOrganization != want.TemplateOrganization || got.TotalAmount != want.TotalAmount ||
		len(got.Body) != 1 || got.Body[0] != want.Body[0] {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestTemplateDocGeneratorErrorsWithoutToolCall(t *testing.T) {
	llm := &fakeDesktopLLM{resp: &claude.Response{Content: []claude.Block{{Type: "text", Text: "просто текст"}}}}
	g := &templateDocGenerator{llm: llm, model: "test-model"}
	if _, err := g.Generate(context.Background(), "x", map[string]any{}); err == nil {
		t.Fatal("expected an error when the model doesn't call generate_doc")
	}
}

func TestTemplateDocCreatorDocxBytesAreARealDocument(t *testing.T) {
	c := &templateDocCreator{}
	data, err := c.CreateDocxBytes(desktop.GeneratedDoc{
		Title: "Служебка", HeaderRight: "Директору", Heading: "СЛУЖЕБНАЯ ЗАПИСКА",
		Body: []string{"Прошу организовать регенерацию."}, SignatureLeft: "Исполнитель", SignatureRight: "12.11.2026",
	}, nil, "Счёт на оплату.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("empty docx bytes")
	}
	// round-trip through docgen's own reader-adjacent package would need
	// internal/docread (a different package) — just check it's a real zip
	// (docx signature) rather than duplicate that test here.
	if string(data[:2]) != "PK" {
		t.Fatalf("not a zip/docx: first bytes = %q", data[:2])
	}
	xml := docxDocumentXML(t, data)
	if !bytes.Contains(xml, []byte(`w:jc w:val="right"`)) || !bytes.Contains(xml, []byte(`w:jc w:val="center"`)) {
		t.Fatal("want a PDF-template approximation: header right-aligned, title centered")
	}
	if !bytes.Contains(xml, []byte("Исполнитель")) || !bytes.Contains(xml, []byte("12.11.2026")) {
		t.Fatal("signature text missing")
	}
}

// TestTemplateDocCreatorClonesDocxTemplateStyle is задача 46 п.5: when the
// template file is itself a .docx, the fallback clones its own paragraph
// styles instead of writing plain approximated text.
func TestTemplateDocCreatorClonesDocxTemplateStyle(t *testing.T) {
	template, err := docgen.RenderDocx(docgen.DocxSpec{Blocks: []docgen.Block{
		{Type: docgen.BlockParagraph, Text: "Генеральному директору ТОО Ромашка", Align: "right"},
		{Type: docgen.BlockHeading, Level: 1, Text: "СЛУЖЕБНАЯ ЗАПИСКА", Align: "center"},
		{Type: docgen.BlockParagraph, Text: "старый текст"},
	}}, "Образец")
	if err != nil {
		t.Fatal(err)
	}
	c := &templateDocCreator{}
	data, err := c.CreateDocxBytes(desktop.GeneratedDoc{
		Title: "Служебка", HeaderRight: "Генеральному директору ТОО Ромашка", Heading: "СЛУЖЕБНАЯ ЗАПИСКА",
		Body: []string{"Прошу организовать регенерацию 5 картриджей."},
	}, template, "Служебка пример.docx")
	if err != nil {
		t.Fatal(err)
	}
	xml := docxDocumentXML(t, data)
	if !bytes.Contains(xml, []byte("регенерацию 5 картриджей")) {
		t.Fatal("new body text missing from the cloned document")
	}
	if !bytes.Contains(xml, []byte(`w:jc w:val="right"`)) || !bytes.Contains(xml, []byte(`w:jc w:val="center"`)) {
		t.Fatal("cloning must carry over the template's own header/heading alignment")
	}
}

func TestTemplateDocCreatorGoogleDocWithoutGoogleConfigured(t *testing.T) {
	c := &templateDocCreator{}
	if _, err := c.CreateGoogleDoc(context.Background(), "tg:1", desktop.GeneratedDoc{Title: "x"}); err == nil {
		t.Fatal("expected an error when Google isn't configured at all")
	}
}
