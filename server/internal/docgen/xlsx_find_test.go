package docgen

import "testing"

func findTestSpec() XlsxSpec {
	return XlsxSpec{Sheets: []Sheet{{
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
			{"2026-11-15", "Развлечения", 150.0},
		},
		Totals: []any{"", "Итого", "=SUM(C2:C5)"},
	}}}
}

func TestFindRowsTextSubstringAcrossAllColumns(t *testing.T) {
	matches, total, err := FindRows(findTestSpec(), "Расходы", "продукт", "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(matches) != 2 {
		t.Fatalf("matches=%d total=%d, want 2/2: %+v", len(matches), total, matches)
	}
	if matches[0].Row != 1 || matches[1].Row != 3 {
		t.Fatalf("rows = %d, %d", matches[0].Row, matches[1].Row)
	}
}

func TestFindRowsRestrictedToOneColumn(t *testing.T) {
	matches, total, err := FindRows(findTestSpec(), "Расходы", "2026-11", "Дата")
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 {
		t.Fatalf("total = %d, want 4", total)
	}
	_ = matches
}

func TestFindRowsNumericMatchesByValueNotSubstring(t *testing.T) {
	matches, total, err := FindRows(findTestSpec(), "Расходы", "15", "Сумма")
	if err != nil {
		t.Fatal(err)
	}
	// 15000 and 150 both contain "15" as a substring, but neither equals 15,
	// so a numeric column must match zero rows here.
	if total != 0 || len(matches) != 0 {
		t.Fatalf("matches=%d total=%d, want 0/0: %+v", len(matches), total, matches)
	}

	matches, total, err = FindRows(findTestSpec(), "Расходы", "15000", "Сумма")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(matches) != 1 || matches[0].Row != 1 {
		t.Fatalf("matches = %+v, total=%d", matches, total)
	}
}

func TestFindRowsIgnoresFormulaCells(t *testing.T) {
	spec := findTestSpec()
	spec.Sheets[0].Rows[0][2] = "=B2"
	matches, total, err := FindRows(spec, "Расходы", "2", "Сумма")
	if err != nil {
		t.Fatal(err)
	}
	if total != 0 || len(matches) != 0 {
		t.Fatalf("expected formula cells to never match, got %+v (total=%d)", matches, total)
	}
}

func TestFindRowsCapsAtMaxFindMatchesButReportsTrueTotal(t *testing.T) {
	rows := make([][]any, 50)
	for i := range rows {
		rows[i] = []any{"2026-11-01", "Продукты", float64(i)}
	}
	spec := XlsxSpec{Sheets: []Sheet{{
		Name:    "Расходы",
		Columns: []Column{{Name: "Дата", Type: ColDate}, {Name: "Категория", Type: ColText}, {Name: "Сумма", Type: ColMoneyKZT}},
		Rows:    rows,
	}}}
	matches, total, err := FindRows(spec, "Расходы", "продукт", "Категория")
	if err != nil {
		t.Fatal(err)
	}
	if total != 50 {
		t.Fatalf("total = %d, want 50", total)
	}
	if len(matches) != MaxFindMatches {
		t.Fatalf("matches returned = %d, want %d", len(matches), MaxFindMatches)
	}
}

func TestFindRowsUnknownSheetOrColumnFails(t *testing.T) {
	if _, _, err := FindRows(findTestSpec(), "Нет такого", "x", ""); err == nil {
		t.Fatal("expected an error for an unknown sheet")
	}
	if _, _, err := FindRows(findTestSpec(), "Расходы", "x", "Нет такой колонки"); err == nil {
		t.Fatal("expected an error for an unknown column")
	}
}

func TestFindRowsEmptyQueryFails(t *testing.T) {
	if _, _, err := FindRows(findTestSpec(), "Расходы", "  ", ""); err == nil {
		t.Fatal("expected an error for an empty query")
	}
}
