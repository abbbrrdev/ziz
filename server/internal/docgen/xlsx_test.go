package docgen

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// zipFileContains re-reads one archive member's raw XML — used for autoFilter
// and chart presence, which this version of excelize does not expose a
// typed getter for.
func zipFileContains(t *testing.T, data []byte, name, substr string) bool {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		raw, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(raw), substr)
	}
	return false
}

func demoExpensesSpec() XlsxSpec {
	return XlsxSpec{Sheets: []Sheet{
		{
			Name: "Расходы",
			Columns: []Column{
				{Name: "Дата", Type: ColDate},
				{Name: "Категория", Type: ColText},
				{Name: "Сумма", Type: ColMoneyKZT},
			},
			Rows: [][]any{
				{"2026-11-01", "Продукты", 15000.0},
				{"2026-11-03", "Транспорт", 3000.0},
				{"2026-11-10", "Продукты", 22000.0},
				{"2026-11-15", "Развлечения", 8000.0},
			},
			Totals: []any{"", "Итого", "=SUM(C2:C5)"},
			Chart:  &Chart{Type: "pie", Title: "Расходы по категориям", CategoryColumn: 2, ValueColumn: 3},
		},
		{
			Name: "Сводка",
			Columns: []Column{
				{Name: "Показатель", Type: ColText},
				{Name: "Значение", Type: ColMoneyKZT},
			},
			Rows: [][]any{
				{"Средний чек", "=AVERAGE(Расходы!C2:C5)"},
				{"Продукты всего", "=SUMIF(Расходы!B2:B5,\"Продукты\",Расходы!C2:C5)"},
			},
		},
	}}
}

func TestRenderXlsxReopensWithExcelize(t *testing.T) {
	data, err := RenderXlsx(demoExpensesSpec())
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("empty file")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) != 2 || sheets[0] != "Расходы" || sheets[1] != "Сводка" {
		t.Fatalf("sheets = %v", sheets)
	}
	header, err := f.GetCellValue("Расходы", "C1")
	if err != nil || header != "Сумма" {
		t.Fatalf("header C1 = %q, err=%v", header, err)
	}
	formula, err := f.GetCellFormula("Расходы", "C6")
	if err != nil || !strings.Contains(formula, "SUM") {
		t.Fatalf("totals formula = %q, err=%v", formula, err)
	}
	formula2, err := f.GetCellFormula("Сводка", "B2")
	if err != nil || !strings.Contains(formula2, "AVERAGE") {
		t.Fatalf("average formula = %q, err=%v", formula2, err)
	}
	panes, err := f.GetPanes("Расходы")
	if err != nil || !panes.Freeze || panes.YSplit != 1 {
		t.Fatalf("panes = %+v, err=%v", panes, err)
	}
	if !zipFileContains(t, data, "xl/worksheets/sheet1.xml", `<autoFilter ref="$A$1:$C$6">`) {
		t.Fatal("expected an autoFilter over A1:C6 in sheet1.xml")
	}
	if !zipFileContains(t, data, "[Content_Types].xml", "chart") {
		t.Fatal("expected a chart part registered in [Content_Types].xml")
	}
	dateVal, err := f.GetCellValue("Расходы", "A2")
	if err != nil || dateVal == "" {
		t.Fatalf("date cell A2 = %q, err=%v", dateVal, err)
	}
}

func TestRenderXlsxRejectsTooManySheets(t *testing.T) {
	spec := XlsxSpec{}
	for i := 0; i < MaxSheets+1; i++ {
		spec.Sheets = append(spec.Sheets, Sheet{
			Name:    "Лист",
			Columns: []Column{{Name: "A", Type: ColText}},
		})
	}
	if _, err := RenderXlsx(spec); err == nil {
		t.Fatal("expected a sheet-count limit error")
	}
}

func TestRenderXlsxRejectsMismatchedRowLength(t *testing.T) {
	spec := XlsxSpec{Sheets: []Sheet{{
		Name:    "Лист",
		Columns: []Column{{Name: "A", Type: ColText}, {Name: "B", Type: ColNumber}},
		Rows:    [][]any{{"x"}},
	}}}
	if _, err := RenderXlsx(spec); err == nil {
		t.Fatal("expected a row-length mismatch error")
	}
}

func TestRenderXlsxRejectsBadDate(t *testing.T) {
	spec := XlsxSpec{Sheets: []Sheet{{
		Name:    "Лист",
		Columns: []Column{{Name: "Дата", Type: ColDate}},
		Rows:    [][]any{{"не дата"}},
	}}}
	if _, err := RenderXlsx(spec); err == nil {
		t.Fatal("expected a date parse error")
	}
}

func TestRenderXlsxSheetNameSanitized(t *testing.T) {
	spec := XlsxSpec{Sheets: []Sheet{{
		Name:    "Траты/отчёт?*",
		Columns: []Column{{Name: "A", Type: ColText}},
		Rows:    [][]any{{"x"}},
	}}}
	data, err := RenderXlsx(spec)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, bad := range []string{"/", "?", "*"} {
		if strings.Contains(f.GetSheetList()[0], bad) {
			t.Fatalf("sheet name still has %q: %v", bad, f.GetSheetList())
		}
	}
}
