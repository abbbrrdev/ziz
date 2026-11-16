package docgen

import "testing"

func bigExpensesSpec(n int) XlsxSpec {
	rows := make([][]any, n)
	for i := range rows {
		rows[i] = []any{"2026-11-01", "Продукты", float64(i + 1)}
	}
	return XlsxSpec{Sheets: []Sheet{{
		Name: "Расходы",
		Columns: []Column{
			{Name: "Дата", Type: ColDate},
			{Name: "Категория", Type: ColText},
			{Name: "Сумма", Type: ColMoneyKZT},
		},
		Rows:   rows,
		Totals: []any{"", "Итого", "=SUM(C2:C" + itoa(n+1) + ")"},
	}}}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestApplyXlsxPatchAddRowsKeepsAllDataAndRewritesTotalsFormula(t *testing.T) {
	spec := bigExpensesSpec(3000)
	ops := []XlsxPatchOp{{
		Op:    "add_rows",
		Sheet: "Расходы",
		Rows: [][]any{
			{"2026-12-01", "Транспорт", 500.0},
			{"2026-12-02", "Транспорт", 600.0},
		},
	}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	sheet := spec.Sheets[0]
	if len(sheet.Rows) != 3002 {
		t.Fatalf("row count = %d, want 3002", len(sheet.Rows))
	}
	if sheet.Rows[3000][1] != "Транспорт" || sheet.Rows[3001][1] != "Транспорт" {
		t.Fatalf("appended rows not found at tail: %+v / %+v", sheet.Rows[3000], sheet.Rows[3001])
	}
	for i := 0; i < 3000; i++ {
		if sheet.Rows[i][2] != float64(i+1) {
			t.Fatalf("row %d lost/corrupted: %+v", i, sheet.Rows[i])
		}
	}
	want := "=SUM(C2:C3003)"
	if sheet.Totals[2] != want {
		t.Fatalf("totals formula = %q, want %q", sheet.Totals[2], want)
	}
}

func TestApplyXlsxPatchDeleteRowsKeepsRemainingDataAndRewritesTotalsFormula(t *testing.T) {
	spec := bigExpensesSpec(3000)
	ops := []XlsxPatchOp{{Op: "delete_rows", Sheet: "Расходы", RowNums: []int{1, 2, 3000}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	sheet := spec.Sheets[0]
	if len(sheet.Rows) != 2997 {
		t.Fatalf("row count = %d, want 2997", len(sheet.Rows))
	}
	// Original rows 1, 2 and 3000 were deleted; row 3 (original) is now first.
	if sheet.Rows[0][2] != float64(3) {
		t.Fatalf("first remaining row = %+v, want value 3", sheet.Rows[0])
	}
	if sheet.Rows[len(sheet.Rows)-1][2] != float64(2999) {
		t.Fatalf("last remaining row = %+v, want value 2999", sheet.Rows[len(sheet.Rows)-1])
	}
	want := "=SUM(C2:C2998)"
	if sheet.Totals[2] != want {
		t.Fatalf("totals formula = %q, want %q", sheet.Totals[2], want)
	}
}

func TestApplyXlsxPatchAddColumnInsertsDefaultForExistingRows(t *testing.T) {
	spec := bigExpensesSpec(5)
	ops := []XlsxPatchOp{{Op: "add_column", Sheet: "Расходы", Name: "Заметка", Type: ColText, Index: 2}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	sheet := spec.Sheets[0]
	if len(sheet.Columns) != 4 || sheet.Columns[1].Name != "Заметка" {
		t.Fatalf("columns = %+v", sheet.Columns)
	}
	for _, row := range sheet.Rows {
		if len(row) != 4 || row[1] != "" {
			t.Fatalf("row not patched: %+v", row)
		}
	}
	if len(sheet.Totals) != 4 {
		t.Fatalf("totals = %+v", sheet.Totals)
	}
}

func TestApplyXlsxPatchDeleteColumnRemovesFromRowsAndTotals(t *testing.T) {
	spec := bigExpensesSpec(3)
	ops := []XlsxPatchOp{{Op: "delete_column", Sheet: "Расходы", Column: "Категория"}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	sheet := spec.Sheets[0]
	if len(sheet.Columns) != 2 {
		t.Fatalf("columns = %+v", sheet.Columns)
	}
	for _, row := range sheet.Rows {
		if len(row) != 2 {
			t.Fatalf("row not patched: %+v", row)
		}
	}
	if len(sheet.Totals) != 2 {
		t.Fatalf("totals = %+v", sheet.Totals)
	}
}

func TestApplyXlsxPatchRenameColumnAndSheet(t *testing.T) {
	spec := bigExpensesSpec(1)
	ops := []XlsxPatchOp{
		{Op: "rename_column", Sheet: "Расходы", Column: "Сумма", Name: "Сумма, ₸"},
		{Op: "rename_sheet", Sheet: "Расходы", Name: "Траты"},
	}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	if spec.Sheets[0].Name != "Траты" {
		t.Fatalf("sheet name = %q", spec.Sheets[0].Name)
	}
	if spec.Sheets[0].Columns[2].Name != "Сумма, ₸" {
		t.Fatalf("column name = %q", spec.Sheets[0].Columns[2].Name)
	}
}

func TestApplyXlsxPatchUpdateCellsByRowAndColumnName(t *testing.T) {
	spec := bigExpensesSpec(5)
	ops := []XlsxPatchOp{{Op: "update_cells", Sheet: "Расходы", Cells: []CellPatch{
		{Row: 3, Column: "Категория", Value: "Развлечения"},
	}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	if spec.Sheets[0].Rows[2][1] != "Развлечения" {
		t.Fatalf("row 3 = %+v", spec.Sheets[0].Rows[2])
	}
	if spec.Sheets[0].Rows[0][1] != "Продукты" {
		t.Fatalf("unrelated row changed: %+v", spec.Sheets[0].Rows[0])
	}
}

func TestApplyXlsxPatchSetFormulaOnTotals(t *testing.T) {
	spec := bigExpensesSpec(5)
	spec.Sheets[0].Totals = nil
	ops := []XlsxPatchOp{{Op: "set_formula", Sheet: "Расходы", Column: "Сумма", Formula: "SUM(C2:C6)"}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	if spec.Sheets[0].Totals[2] != "=SUM(C2:C6)" {
		t.Fatalf("totals = %+v", spec.Sheets[0].Totals)
	}
}

func TestApplyXlsxPatchAddSheet(t *testing.T) {
	spec := bigExpensesSpec(1)
	ops := []XlsxPatchOp{{Op: "add_sheet", Name: "Сводка", Columns: []Column{{Name: "Показатель", Type: ColText}}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	if len(spec.Sheets) != 2 || spec.Sheets[1].Name != "Сводка" {
		t.Fatalf("sheets = %+v", spec.Sheets)
	}
}

func TestApplyXlsxPatchUnknownSheetFails(t *testing.T) {
	spec := bigExpensesSpec(1)
	ops := []XlsxPatchOp{{Op: "rename_sheet", Sheet: "Нет такого", Name: "x"}}
	if err := ApplyXlsxPatch(&spec, ops); err == nil {
		t.Fatal("expected an error for an unknown sheet")
	}
}

func TestApplyXlsxPatchThenRenderProducesValidFile(t *testing.T) {
	spec := bigExpensesSpec(3000)
	ops := []XlsxPatchOp{
		{Op: "add_rows", Sheet: "Расходы", Rows: [][]any{{"2026-12-01", "Транспорт", 500.0}}},
		{Op: "add_column", Sheet: "Расходы", Name: "Заметка", Type: ColText},
	}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	data, err := RenderXlsx(spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("empty file")
	}
}

func TestAbbreviateXlsxCapsRowsButKeepsTotalCount(t *testing.T) {
	spec := bigExpensesSpec(3000)
	out := AbbreviateXlsx(spec)
	if len(out) != 1 {
		t.Fatalf("sheets = %+v", out)
	}
	if len(out[0].Rows) != MaxRowsForGet {
		t.Fatalf("rows returned = %d, want %d", len(out[0].Rows), MaxRowsForGet)
	}
	if out[0].RowCount != 3000 {
		t.Fatalf("row_count = %d, want 3000", out[0].RowCount)
	}
}

func TestApplyXlsxPatchRewritesAbsoluteReferenceFormula(t *testing.T) {
	spec := bigExpensesSpec(3000)
	spec.Sheets[0].Totals[2] = "=SUM($C$2:$C$3001)"
	ops := []XlsxPatchOp{{Op: "add_rows", Sheet: "Расходы", Rows: [][]any{{"2026-12-01", "Транспорт", 500.0}}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	want := "=SUM($C$2:$C$3002)"
	if got := spec.Sheets[0].Totals[2]; got != want {
		t.Fatalf("totals formula = %q, want %q", got, want)
	}
}

func TestApplyXlsxPatchDoesNotRewriteCrossSheetReference(t *testing.T) {
	spec := bigExpensesSpec(3000)
	// Both a same-sheet range ending at the old last row and a reference to
	// another sheet's range that happens to end at the same row number —
	// only the first must move.
	spec.Sheets[0].Totals[2] = "=SUM(C2:C3001)+SUM('Траты'!B2:B3001)"
	ops := []XlsxPatchOp{{Op: "add_rows", Sheet: "Расходы", Rows: [][]any{{"2026-12-01", "Транспорт", 500.0}}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	want := "=SUM(C2:C3002)+SUM('Траты'!B2:B3001)"
	if got := spec.Sheets[0].Totals[2]; got != want {
		t.Fatalf("totals formula = %q, want %q", got, want)
	}
}

func TestApplyXlsxPatchDoesNotRewriteUnquotedCrossSheetReference(t *testing.T) {
	spec := bigExpensesSpec(3000)
	spec.Sheets[0].Totals[2] = "=SUM(C2:C3001)+Траты!B2:B3001"
	ops := []XlsxPatchOp{{Op: "delete_rows", Sheet: "Расходы", RowNums: []int{3000}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	want := "=SUM(C2:C3000)+Траты!B2:B3001"
	if got := spec.Sheets[0].Totals[2]; got != want {
		t.Fatalf("totals formula = %q, want %q", got, want)
	}
}

func TestApplyXlsxPatchRewritesQualifiedReferencesAcrossWorkbook(t *testing.T) {
	spec := bigExpensesSpec(49)
	spec.Sheets[0].Name = "Траты"
	spec.Sheets = append(spec.Sheets,
		Sheet{
			Name: "Сводка",
			Columns: []Column{
				{Name: "Показатель", Type: ColText},
				{Name: "Значение", Type: ColNumber},
			},
			Rows: [][]any{
				{"Итого", "=SUM('Траты'!B2:B50)"},
				{"Такси", `=SUMIF('Траты'!C2:C50;"Такси";'Траты'!B2:B50)`},
				{"С доходами", "=SUM('Траты'!B2:B50)+'Доходы'!B2:B10"},
				{"Без кавычек", "=SUM(Траты!$B$2:$B$50)"},
			},
		},
		Sheet{Name: "Доходы", Columns: []Column{{Name: "Сумма", Type: ColNumber}}},
	)

	add := XlsxPatchOp{Op: "add_rows", Sheet: "Траты", Rows: [][]any{{"2026-12-01", "Такси", 500.0}}}
	if err := ApplyXlsxPatch(&spec, []XlsxPatchOp{add}); err != nil {
		t.Fatal(err)
	}
	wantAfterAdd := []any{
		"=SUM('Траты'!B2:B51)",
		`=SUMIF('Траты'!C2:C51;"Такси";'Траты'!B2:B51)`,
		"=SUM('Траты'!B2:B51)+'Доходы'!B2:B10",
		"=SUM(Траты!$B$2:$B$51)",
	}
	for i, want := range wantAfterAdd {
		if got := spec.Sheets[1].Rows[i][1]; got != want {
			t.Fatalf("formula after add at row %d = %q, want %q", i+1, got, want)
		}
	}

	if err := ApplyXlsxPatch(&spec, []XlsxPatchOp{{Op: "delete_rows", Sheet: "Траты", RowNums: []int{50}}}); err != nil {
		t.Fatal(err)
	}
	wantAfterDelete := []any{
		"=SUM('Траты'!B2:B50)",
		`=SUMIF('Траты'!C2:C50;"Такси";'Траты'!B2:B50)`,
		"=SUM('Траты'!B2:B50)+'Доходы'!B2:B10",
		"=SUM(Траты!$B$2:$B$50)",
	}
	for i, want := range wantAfterDelete {
		if got := spec.Sheets[1].Rows[i][1]; got != want {
			t.Fatalf("formula after delete at row %d = %q, want %q", i+1, got, want)
		}
	}
}

func TestApplyXlsxPatchDeleteRowsAtRangeBoundary(t *testing.T) {
	spec := bigExpensesSpec(3000)
	// Delete exactly the last data row — the boundary of the SUM range.
	ops := []XlsxPatchOp{{Op: "delete_rows", Sheet: "Расходы", RowNums: []int{3000}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	sheet := spec.Sheets[0]
	if len(sheet.Rows) != 2999 {
		t.Fatalf("row count = %d, want 2999", len(sheet.Rows))
	}
	want := "=SUM(C2:C3000)"
	if sheet.Totals[2] != want {
		t.Fatalf("totals formula = %q, want %q", sheet.Totals[2], want)
	}
}

func TestApplyXlsxPatchDeleteAllRowsCollapsesRange(t *testing.T) {
	spec := bigExpensesSpec(5)
	rowNums := []int{1, 2, 3, 4, 5}
	ops := []XlsxPatchOp{{Op: "delete_rows", Sheet: "Расходы", RowNums: rowNums}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	sheet := spec.Sheets[0]
	if len(sheet.Rows) != 0 {
		t.Fatalf("row count = %d, want 0", len(sheet.Rows))
	}
	want := "=SUM(C2:C1)"
	if sheet.Totals[2] != want {
		t.Fatalf("totals formula = %q, want %q", sheet.Totals[2], want)
	}
}

func TestApplyXlsxPatchAddRowsOnSheetWithoutTotalsDoesNotPanic(t *testing.T) {
	spec := bigExpensesSpec(5)
	spec.Sheets[0].Totals = nil
	ops := []XlsxPatchOp{{Op: "add_rows", Sheet: "Расходы", Rows: [][]any{{"2026-12-01", "Транспорт", 500.0}}}}
	if err := ApplyXlsxPatch(&spec, ops); err != nil {
		t.Fatal(err)
	}
	if spec.Sheets[0].Totals != nil {
		t.Fatalf("totals = %+v, want nil", spec.Sheets[0].Totals)
	}
	if len(spec.Sheets[0].Rows) != 6 {
		t.Fatalf("row count = %d, want 6", len(spec.Sheets[0].Rows))
	}
}

func TestAbbreviateXlsxSmallSheetReturnsAllRows(t *testing.T) {
	spec := bigExpensesSpec(3)
	out := AbbreviateXlsx(spec)
	if len(out[0].Rows) != 3 || out[0].RowCount != 3 {
		t.Fatalf("out = %+v", out[0])
	}
}
