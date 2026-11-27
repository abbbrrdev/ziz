package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
	"github.com/rauan/ziz/internal/web"
)

// fakeDocumentChannel is a fakeChannel that also supports SendDocument, so
// tests can assert on the real filename and bytes delivered.
type fakeDocumentChannel struct {
	fakeChannel
	docsTo       []string
	docsFilename []string
	docsData     [][]byte
}

func (f *fakeDocumentChannel) SendDocument(_ context.Context, to, filename string, data []byte) error {
	f.docsTo = append(f.docsTo, to)
	f.docsFilename = append(f.docsFilename, filename)
	f.docsData = append(f.docsData, data)
	return nil
}

func newDocsTestApp(t *testing.T) (*app, *docstore.Store) {
	t.Helper()
	store, err := docstore.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		cfg:      &config.Config{PublicURL: "https://ziz.example.kz"},
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		docStore: store,
	}
	return a, store
}

func simpleXlsxDocSpec() docgen.Spec {
	return docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name:    "Лист1",
		Columns: []docgen.Column{{Name: "A", Type: docgen.ColText}},
		Rows:    [][]any{{"x"}},
	}}}}
}

func TestDocManagerCreateDeliversDocumentAndReturnsURL(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	m := newDocManager(a, router{plugins: []Channel{wa}}, store)

	res, err := m.Create(context.Background(), "wa:1", "Расходы ноябрь 2026", simpleXlsxDocSpec())
	if err != nil {
		t.Fatal(err)
	}
	if len(wa.docsTo) != 1 || wa.docsTo[0] != "wa:1" || wa.docsFilename[0] != "Расходы ноябрь 2026.xlsx" || len(wa.docsData[0]) == 0 {
		t.Fatalf("delivery = %+v / %+v / %d bytes", wa.docsTo, wa.docsFilename, len(wa.docsData))
	}
	if !strings.HasPrefix(res.URL, "https://ziz.example.kz/d/") {
		t.Fatalf("url = %q", res.URL)
	}
	if res.Summary != "1 лист" || res.Kind != "xlsx" {
		t.Fatalf("result = %+v", res)
	}
}

func TestDocResultSizeKBRoundsUpLikePreview(t *testing.T) {
	a, store := newDocsTestApp(t)
	m := newDocManager(a, router{}, store)
	res := m.toResult(docstore.Doc{SizeBytes: 7*1024 + 1})
	if res.SizeKB != 8 {
		t.Fatalf("size_kb = %d, want 8", res.SizeKB)
	}
}

func TestDocManagerCreateFallsBackWhenChannelCannotSendDocuments(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeChannel{} // text-only: no SendDocument
	m := newDocManager(a, router{plugins: []Channel{wa}}, store)

	res, err := m.Create(context.Background(), "wa:1", "Траты", simpleXlsxDocSpec())
	if err != nil {
		t.Fatalf("a channel without document support must not fail the whole create: %v", err)
	}
	if res.URL == "" {
		t.Fatal("expected a download URL even when the channel can't deliver the file itself")
	}
}

func TestDocManagerUpdateKeepsSameURL(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	m := newDocManager(a, router{plugins: []Channel{wa}}, store)

	created, err := m.Create(context.Background(), "wa:1", "Траты", simpleXlsxDocSpec())
	if err != nil {
		t.Fatal(err)
	}
	spec2 := simpleXlsxDocSpec()
	spec2.Xlsx.Sheets[0].Rows = append(spec2.Xlsx.Sheets[0].Rows, []any{"y"})
	updated, err := m.Update(context.Background(), "wa:1", created.ID, "", spec2)
	if err != nil {
		t.Fatal(err)
	}
	if updated.URL != created.URL {
		t.Fatalf("url changed: %q -> %q", created.URL, updated.URL)
	}
	if len(wa.docsTo) != 2 {
		t.Fatalf("expected the file to be re-delivered on update, deliveries=%d", len(wa.docsTo))
	}
}

func bigExpensesDocSpec(n int) docgen.Spec {
	rows := make([][]any, n)
	for i := range rows {
		rows[i] = []any{"Продукты", float64(i + 1)}
	}
	return docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name:    "Расходы",
		Columns: []docgen.Column{{Name: "Категория", Type: docgen.ColText}, {Name: "Сумма", Type: docgen.ColMoneyKZT}},
		Rows:    rows,
	}}}}
}

func TestDocManagerUpdatePatchKeepsSameURLAndRedelivers(t *testing.T) {
	a, store := newDocsTestApp(t)
	wa := &fakeDocumentChannel{}
	m := newDocManager(a, router{plugins: []Channel{wa}}, store)

	created, err := m.Create(context.Background(), "wa:1", "Расходы", bigExpensesDocSpec(3000))
	if err != nil {
		t.Fatal(err)
	}
	ops := []docgen.XlsxPatchOp{{Op: "add_rows", Sheet: "Расходы", Rows: [][]any{{"Транспорт", 500.0}}}}
	updated, err := m.UpdatePatch(context.Background(), "wa:1", created.ID, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	if updated.URL != created.URL {
		t.Fatalf("url changed: %q -> %q", created.URL, updated.URL)
	}
	if len(wa.docsTo) != 2 {
		t.Fatalf("expected the file to be re-delivered on patch, deliveries=%d", len(wa.docsTo))
	}
	_, spec, err := m.Get("wa:1", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Xlsx.Sheets[0].Rows) != 3001 {
		t.Fatalf("row count = %d, want 3001", len(spec.Xlsx.Sheets[0].Rows))
	}
}

func TestDocManagerFindLocatesRowByColumnAndQuery(t *testing.T) {
	a, store := newDocsTestApp(t)
	m := newDocManager(a, router{}, store)
	spec := docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name:    "Расходы",
		Columns: []docgen.Column{{Name: "Категория", Type: docgen.ColText}, {Name: "Сумма", Type: docgen.ColMoneyKZT}},
		Rows:    [][]any{{"Продукты", 15000.0}, {"Транспорт", 3000.0}},
	}}}}
	created, err := m.Create(context.Background(), "wa:1", "Расходы", spec)
	if err != nil {
		t.Fatal(err)
	}
	res, err := m.Find("wa:1", created.ID, "Расходы", "транспорт", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalMatches != 1 || len(res.Matches) != 1 || res.Matches[0].Row != 2 {
		t.Fatalf("result = %+v", res)
	}
}

func TestDocManagerFindRejectsNonXlsx(t *testing.T) {
	a, store := newDocsTestApp(t)
	m := newDocManager(a, router{}, store)
	docxSpec := docgen.Spec{Kind: docgen.Docx, Docx: &docgen.DocxSpec{Blocks: []docgen.Block{{Type: docgen.BlockParagraph, Text: "x"}}}}
	created, err := m.Create(context.Background(), "wa:1", "План", docxSpec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Find("wa:1", created.ID, "x", "y", ""); err == nil {
		t.Fatal("expected an error finding rows in a non-xlsx document")
	}
}

func TestDocManagerGetListDelete(t *testing.T) {
	a, store := newDocsTestApp(t)
	m := newDocManager(a, router{}, store)
	created, err := m.Create(context.Background(), "wa:1", "Траты", simpleXlsxDocSpec())
	if err != nil {
		t.Fatal(err)
	}
	got, spec, err := m.Get("wa:1", created.ID)
	if err != nil || got.ID != created.ID || spec.Kind != docgen.Xlsx {
		t.Fatalf("get = %+v / %+v, err=%v", got, spec, err)
	}
	if list := m.List("wa:1"); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
	if err := m.Delete("wa:1", created.ID); err != nil {
		t.Fatal(err)
	}
	if list := m.List("wa:1"); len(list) != 0 {
		t.Fatalf("expected no docs after delete, got %+v", list)
	}
}

func TestHandleDocDownloadServesFileWithContentDisposition(t *testing.T) {
	a, store := newDocsTestApp(t)
	a.web = web.New("https://ziz.example.kz", a.log)
	doc, _, err := store.Create("wa:1", "Расходы ноябрь 2026", simpleXlsxDocSpec())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /d/{token}", a.handleDocDownload)

	req := httptest.NewRequest(http.MethodGet, "/d/"+doc.Token+"?dl=1", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("content-type = %q", ct)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "filename*=UTF-8''") || !strings.Contains(cd, "2026.xlsx") {
		t.Fatalf("content-disposition = %q", cd)
	}
	if rec.Body.Len() == 0 {
		t.Fatal("empty body")
	}
}

func TestHandleDocDownloadRendersOGPreviewAndDownloadButton(t *testing.T) {
	a, store := newDocsTestApp(t)
	a.web = web.New("https://ziz.example.kz", a.log)
	doc, _, err := store.Create("wa:1", "Расходы ноябрь 2026", simpleXlsxDocSpec())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /d/{token}", a.handleDocDownload)
	req := httptest.NewRequest(http.MethodGet, "/d/"+doc.Token, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		`property="og:title" content="` + doc.Filename + `"`,
		`property="og:description" content="Таблица Excel · ` + formatDocSize(doc.SizeBytes, "ru") + `"`,
		`property="og:image" content="https://ziz.example.kz/og/doc-xlsx.png"`,
		`href="https://ziz.example.kz/d/` + doc.Token + `?dl=1">Скачать</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("preview missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `http-equiv="refresh"`) {
		t.Fatal("document preview must stay open so the download button is usable")
	}
}

func TestDocPreviewUsesDistinctTypeCards(t *testing.T) {
	for kind, wantImage := range map[docgen.Kind]string{
		docgen.Xlsx: "doc-xlsx",
		docgen.Docx: "doc-docx",
		docgen.Pptx: "doc-pptx",
	} {
		if _, image, ok := docPreviewInfo(kind, "ru"); !ok || image != wantImage {
			t.Errorf("docPreviewInfo(%q) image=%q ok=%t", kind, image, ok)
		}
	}
}

func TestHandleDocDownloadUnknownTokenIs404(t *testing.T) {
	a, _ := newDocsTestApp(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /d/{token}", a.handleDocDownload)

	req := httptest.NewRequest(http.MethodGet, "/d/does-not-exist", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
