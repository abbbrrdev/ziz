package docstore

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/docgen"
)

func simpleXlsxSpec() docgen.Spec {
	return docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name:    "Лист1",
		Columns: []docgen.Column{{Name: "A", Type: docgen.ColText}},
		Rows:    [][]any{{"x"}},
	}}}}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStoreCreateGetListDelete(t *testing.T) {
	s := openTestStore(t)
	doc, data, err := s.Create("tg:1", "Расходы ноябрь 2026", simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || doc.ID == "" || doc.Token == "" {
		t.Fatalf("doc = %+v", doc)
	}
	if doc.Filename != "Расходы ноябрь 2026.xlsx" {
		t.Fatalf("filename = %q", doc.Filename)
	}
	if doc.Summary != "1 лист" {
		t.Fatalf("summary = %q", doc.Summary)
	}

	got, spec, err := s.Get("tg:1", doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != doc.ID || spec.Kind != docgen.Xlsx {
		t.Fatalf("get = %+v / %+v", got, spec)
	}

	if list := s.List("tg:1"); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}

	if _, _, err := s.Get("tg:2", doc.ID); err != ErrOwner {
		t.Fatalf("other owner should get ErrOwner, got %v", err)
	}

	if err := s.Delete("tg:1", doc.ID); err != nil {
		t.Fatal(err)
	}
	if list := s.List("tg:1"); len(list) != 0 {
		t.Fatalf("expected no docs after delete, got %+v", list)
	}
	if _, _, err := s.GetByToken(doc.Token); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestStoreUpdateKeepsIDAndToken(t *testing.T) {
	s := openTestStore(t)
	doc, _, err := s.Create("tg:1", "План", simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	spec2 := simpleXlsxSpec()
	spec2.Xlsx.Sheets[0].Rows = append(spec2.Xlsx.Sheets[0].Rows, []any{"y"})
	updated, data, err := s.Update("tg:1", doc.ID, "", spec2)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != doc.ID || updated.Token != doc.Token {
		t.Fatalf("update changed id/token: %+v vs %+v", updated, doc)
	}
	if len(data) == 0 {
		t.Fatal("empty rendered data")
	}
	_, spec, err := s.Get("tg:1", doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Xlsx.Sheets[0].Rows) != 2 {
		t.Fatalf("spec not updated: %+v", spec.Xlsx.Sheets[0].Rows)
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
		Totals:  []any{"Итого", "=SUM(B2:B" + fmt.Sprint(n+1) + ")"},
	}}}}
}

func TestStoreUpdateRejectsFullReplaceOverRowLimit(t *testing.T) {
	s := openTestStore(t)
	doc, _, err := s.Create("tg:1", "Расходы", bigExpensesDocSpec(201))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Update("tg:1", doc.ID, "", bigExpensesDocSpec(201)); err == nil {
		t.Fatal("expected a full-replace row-limit error above 200 rows")
	}
}

func TestStoreUpdatePatchKeepsAllRowsAndRewritesTotalsFormula(t *testing.T) {
	s := openTestStore(t)
	doc, _, err := s.Create("tg:1", "Расходы", bigExpensesDocSpec(3000))
	if err != nil {
		t.Fatal(err)
	}
	ops := []docgen.XlsxPatchOp{{
		Op: "add_rows", Sheet: "Расходы",
		Rows: [][]any{{"Транспорт", 500.0}, {"Транспорт", 600.0}},
	}}
	updated, data, err := s.UpdatePatch("tg:1", doc.ID, "", ops)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != doc.ID || updated.Token != doc.Token {
		t.Fatalf("patch changed id/token: %+v vs %+v", updated, doc)
	}
	if len(data) == 0 {
		t.Fatal("empty rendered data")
	}
	_, spec, err := s.Get("tg:1", doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	sheet := spec.Xlsx.Sheets[0]
	if len(sheet.Rows) != 3002 {
		t.Fatalf("row count = %d, want 3002", len(sheet.Rows))
	}
	for i := 0; i < 3000; i++ {
		if sheet.Rows[i][1] != float64(i+1) {
			t.Fatalf("row %d lost/corrupted: %+v", i, sheet.Rows[i])
		}
	}
	want := "=SUM(B2:B3003)"
	if sheet.Totals[1] != want {
		t.Fatalf("totals formula = %q, want %q", sheet.Totals[1], want)
	}
}

func TestStoreUpdatePatchRejectsNonXlsx(t *testing.T) {
	s := openTestStore(t)
	docxSpec := docgen.Spec{Kind: docgen.Docx, Docx: &docgen.DocxSpec{Blocks: []docgen.Block{{Type: docgen.BlockParagraph, Text: "x"}}}}
	doc, _, err := s.Create("tg:1", "План", docxSpec)
	if err != nil {
		t.Fatal(err)
	}
	ops := []docgen.XlsxPatchOp{{Op: "add_rows", Sheet: "x", Rows: [][]any{{"y"}}}}
	if _, _, err := s.UpdatePatch("tg:1", doc.ID, "", ops); err == nil {
		t.Fatal("expected an error patching a non-xlsx document")
	}
}

func TestStoreUpdateWrongOwnerFails(t *testing.T) {
	s := openTestStore(t)
	doc, _, err := s.Create("tg:1", "План", simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Update("tg:2", doc.ID, "", simpleXlsxSpec()); err != ErrOwner {
		t.Fatalf("expected ErrOwner, got %v", err)
	}
}

func TestStoreUpdateRejectsKindChange(t *testing.T) {
	s := openTestStore(t)
	doc, _, err := s.Create("tg:1", "План", simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	docxSpec := docgen.Spec{Kind: docgen.Docx, Docx: &docgen.DocxSpec{Blocks: []docgen.Block{{Type: docgen.BlockParagraph, Text: "x"}}}}
	if _, _, err := s.Update("tg:1", doc.ID, "", docxSpec); err == nil {
		t.Fatal("expected an error changing xlsx -> docx")
	}
}

func TestStorePerUserLimit(t *testing.T) {
	s := openTestStore(t)
	s.SetPerUserLimit(2)
	if _, _, err := s.Create("tg:1", "A", simpleXlsxSpec()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create("tg:1", "B", simpleXlsxSpec()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create("tg:1", "C", simpleXlsxSpec()); err == nil {
		t.Fatal("expected the per-user limit to reject a third document")
	}
	// A different owner is not affected by tg:1's limit.
	if _, _, err := s.Create("tg:2", "D", simpleXlsxSpec()); err != nil {
		t.Fatal(err)
	}
}

func TestStoreTTLExpiry(t *testing.T) {
	s := openTestStore(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return start }
	doc, _, err := s.Create("tg:1", "Старый", simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return start.Add(DefaultTTL + time.Hour) }
	if list := s.List("tg:1"); len(list) != 0 {
		t.Fatalf("expected the document to have expired, got %+v", list)
	}
	if _, _, err := s.GetByToken(doc.Token); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound for an expired token, got %v", err)
	}
}

func TestStoreReopenSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	s1, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := s1.Create("tg:1", "Переживёт рестарт", simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, data, err := s2.GetByToken(doc.Token)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != doc.ID || len(data) == 0 {
		t.Fatalf("got = %+v, data len = %d", got, len(data))
	}
}

func TestStoreFilenameSanitizesForbiddenCharacters(t *testing.T) {
	s := openTestStore(t)
	doc, _, err := s.Create("tg:1", `Траты/отчёт?*2026`, simpleXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"/", "?", "*"} {
		if strings.Contains(doc.Filename, bad) {
			t.Fatalf("filename still has %q: %q", bad, doc.Filename)
		}
	}
}
