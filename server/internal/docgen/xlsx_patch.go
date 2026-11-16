package docgen

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// CellPatch is one update_cells target: Row is 1-based and counts data rows
// only (the header occupies row 1 on the rendered sheet, but is not part of
// Sheet.Rows), Column is an existing column's name.
type CellPatch struct {
	Row    int    `json:"row"`
	Column string `json:"column"`
	Value  any    `json:"value"`
}

// XlsxPatchOp is one in-place edit applied to a stored XlsxSpec by
// ApplyXlsxPatch (задача 30 доработка) — the point is a model editing a
// 3000-row table never has to resend every row through doc_update, only the
// handful of ops that describe the actual change. Fields not used by Op are
// ignored; docgen.Validate still runs on the result before rendering, so
// structural mistakes (duplicate sheet names, bad column type, …) are
// reported the same way a full spec replace would report them.
type XlsxPatchOp struct {
	Op      string      `json:"op"`
	Sheet   string      `json:"sheet,omitempty"`
	Name    string      `json:"name,omitempty"`   // new name: add_column/add_sheet/rename_column/rename_sheet target
	Column  string      `json:"column,omitempty"` // existing column name: rename_column/delete_column/set_formula
	Type    ColumnType  `json:"type,omitempty"`   // add_column
	Width   float64     `json:"width,omitempty"`  // add_column
	Index   int         `json:"index,omitempty"`  // add_column/add_rows: 1-based insert position, 0 = append
	Default any         `json:"default,omitempty"`
	Rows    [][]any     `json:"rows,omitempty"`     // add_rows
	RowNums []int       `json:"row_nums,omitempty"` // delete_rows: 1-based data rows
	Cells   []CellPatch `json:"cells,omitempty"`    // update_cells
	Columns []Column    `json:"columns,omitempty"`  // add_sheet
	Formula string      `json:"formula,omitempty"`  // set_formula
	Target  string      `json:"target,omitempty"`   // set_formula: "totals" (default) or a 1-based row number as a string
}

// ApplyXlsxPatch applies ops to spec in order, mutating it in place. It
// stops at the first failing op so the caller can report which one and why;
// spec is left partially modified in that case, matching docstore.Update's
// existing all-or-nothing behavior via its own error return (the caller
// never persists a spec that failed to apply).
func ApplyXlsxPatch(spec *XlsxSpec, ops []XlsxPatchOp) error {
	for i, op := range ops {
		if err := applyXlsxPatchOp(spec, op); err != nil {
			return fmt.Errorf("операция %d (%s): %w", i+1, op.Op, err)
		}
	}
	return nil
}

func applyXlsxPatchOp(spec *XlsxSpec, op XlsxPatchOp) error {
	if op.Op == "add_sheet" {
		return applyAddSheet(spec, op)
	}
	idx, err := findSheetIndex(spec, op.Sheet)
	if err != nil {
		return err
	}
	switch op.Op {
	case "rename_sheet":
		return applyRenameSheet(spec, idx, op)
	case "add_column":
		return applyAddColumn(spec, idx, op)
	case "rename_column":
		return applyRenameColumn(spec, idx, op)
	case "delete_column":
		return applyDeleteColumn(spec, idx, op)
	case "add_rows":
		return applyAddRows(spec, idx, op)
	case "delete_rows":
		return applyDeleteRows(spec, idx, op)
	case "update_cells":
		return applyUpdateCells(spec, idx, op)
	case "set_formula":
		return applySetFormula(spec, idx, op)
	default:
		return fmt.Errorf("неизвестная операция %q (ожидается add_column, rename_column, delete_column, "+
			"add_rows, update_cells, delete_rows, set_formula, add_sheet или rename_sheet)", op.Op)
	}
}

func findSheetIndex(spec *XlsxSpec, name string) (int, error) {
	for i, sh := range spec.Sheets {
		if strings.EqualFold(sh.Name, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("лист %q не найден", name)
}

func findColumnIndex(sheet *Sheet, name string) (int, error) {
	for i, c := range sheet.Columns {
		if strings.EqualFold(c.Name, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("колонка %q не найдена", name)
}

func applyAddSheet(spec *XlsxSpec, op XlsxPatchOp) error {
	name := strings.TrimSpace(op.Name)
	if name == "" {
		return fmt.Errorf("add_sheet: нужно имя нового листа (name)")
	}
	if len(op.Columns) == 0 {
		return fmt.Errorf("add_sheet: нужны колонки (columns)")
	}
	spec.Sheets = append(spec.Sheets, Sheet{Name: name, Columns: op.Columns})
	return nil
}

func applyRenameSheet(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	name := strings.TrimSpace(op.Name)
	if name == "" {
		return fmt.Errorf("rename_sheet: нужно новое имя (name)")
	}
	spec.Sheets[idx].Name = name
	return nil
}

func columnZeroValue(t ColumnType) any {
	switch t {
	case ColNumber, ColMoneyKZT, ColPercent:
		return 0
	default:
		return ""
	}
}

func applyAddColumn(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	name := strings.TrimSpace(op.Name)
	if name == "" {
		return fmt.Errorf("add_column: нужно имя новой колонки (name)")
	}
	col := Column{Name: name, Type: op.Type, Width: op.Width}
	if col.Type == "" {
		col.Type = ColText
	}
	pos := op.Index
	if pos <= 0 || pos > len(sheet.Columns)+1 {
		pos = len(sheet.Columns) + 1
	}
	at := pos - 1

	cols := make([]Column, 0, len(sheet.Columns)+1)
	cols = append(cols, sheet.Columns[:at]...)
	cols = append(cols, col)
	cols = append(cols, sheet.Columns[at:]...)
	sheet.Columns = cols

	fill := op.Default
	if fill == nil {
		fill = columnZeroValue(col.Type)
	}
	for r, row := range sheet.Rows {
		newRow := make([]any, 0, len(row)+1)
		newRow = append(newRow, row[:at]...)
		newRow = append(newRow, fill)
		newRow = append(newRow, row[at:]...)
		sheet.Rows[r] = newRow
	}
	if sheet.Totals != nil {
		newTotals := make([]any, 0, len(sheet.Totals)+1)
		newTotals = append(newTotals, sheet.Totals[:at]...)
		newTotals = append(newTotals, "")
		newTotals = append(newTotals, sheet.Totals[at:]...)
		sheet.Totals = newTotals
	}
	return nil
}

func applyRenameColumn(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	ci, err := findColumnIndex(sheet, op.Column)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(op.Name)
	if name == "" {
		return fmt.Errorf("rename_column: нужно новое имя (name)")
	}
	sheet.Columns[ci].Name = name
	return nil
}

func applyDeleteColumn(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	ci, err := findColumnIndex(sheet, op.Column)
	if err != nil {
		return err
	}
	if len(sheet.Columns) <= 1 {
		return fmt.Errorf("delete_column: у листа %q останется 0 колонок — удали весь лист вместо этого", sheet.Name)
	}
	sheet.Columns = append(sheet.Columns[:ci], sheet.Columns[ci+1:]...)
	for r, row := range sheet.Rows {
		sheet.Rows[r] = append(row[:ci], row[ci+1:]...)
	}
	if sheet.Totals != nil {
		sheet.Totals = append(sheet.Totals[:ci], sheet.Totals[ci+1:]...)
	}
	if sheet.Chart != nil {
		removed := ci + 1
		if sheet.Chart.CategoryColumn == removed || sheet.Chart.ValueColumn == removed {
			sheet.Chart = nil
		} else {
			if sheet.Chart.CategoryColumn > removed {
				sheet.Chart.CategoryColumn--
			}
			if sheet.Chart.ValueColumn > removed {
				sheet.Chart.ValueColumn--
			}
		}
	}
	return nil
}

func applyAddRows(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	if len(op.Rows) == 0 {
		return fmt.Errorf("add_rows: нужны строки (rows)")
	}
	for i, row := range op.Rows {
		if len(row) != len(sheet.Columns) {
			return fmt.Errorf("add_rows: строка %d — %d значений, а колонок %d", i+1, len(row), len(sheet.Columns))
		}
	}
	oldCount := len(sheet.Rows)
	pos := op.Index
	if pos <= 0 || pos > oldCount+1 {
		pos = oldCount + 1
	}
	at := pos - 1

	rows := make([][]any, 0, oldCount+len(op.Rows))
	rows = append(rows, sheet.Rows[:at]...)
	rows = append(rows, op.Rows...)
	rows = append(rows, sheet.Rows[at:]...)
	sheet.Rows = rows

	rewriteWorkbookFormulas(spec, sheet.Name, oldCount, len(sheet.Rows))
	return nil
}

func applyDeleteRows(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	if len(op.RowNums) == 0 {
		return fmt.Errorf("delete_rows: нужны номера строк (row_nums)")
	}
	oldCount := len(sheet.Rows)
	toDelete := map[int]bool{}
	for _, n := range op.RowNums {
		if n < 1 || n > oldCount {
			return fmt.Errorf("delete_rows: строки %d не существует (всего строк: %d)", n, oldCount)
		}
		toDelete[n-1] = true
	}
	kept := sheet.Rows[:0:0]
	for i, row := range sheet.Rows {
		if !toDelete[i] {
			kept = append(kept, row)
		}
	}
	sheet.Rows = kept

	rewriteWorkbookFormulas(spec, sheet.Name, oldCount, len(sheet.Rows))
	return nil
}

func applyUpdateCells(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	if len(op.Cells) == 0 {
		return fmt.Errorf("update_cells: нужны ячейки (cells)")
	}
	for _, c := range op.Cells {
		if c.Row < 1 || c.Row > len(sheet.Rows) {
			return fmt.Errorf("update_cells: строки %d не существует (всего строк: %d)", c.Row, len(sheet.Rows))
		}
		ci, err := findColumnIndex(sheet, c.Column)
		if err != nil {
			return err
		}
		sheet.Rows[c.Row-1][ci] = c.Value
	}
	return nil
}

func applySetFormula(spec *XlsxSpec, idx int, op XlsxPatchOp) error {
	sheet := &spec.Sheets[idx]
	ci, err := findColumnIndex(sheet, op.Column)
	if err != nil {
		return err
	}
	formula := strings.TrimSpace(op.Formula)
	if formula == "" {
		return fmt.Errorf("set_formula: нужна формула (formula)")
	}
	if !strings.HasPrefix(formula, "=") {
		formula = "=" + formula
	}
	target := strings.TrimSpace(op.Target)
	if target == "" || strings.EqualFold(target, "totals") {
		if sheet.Totals == nil {
			sheet.Totals = make([]any, len(sheet.Columns))
			for i := range sheet.Totals {
				sheet.Totals[i] = ""
			}
		}
		sheet.Totals[ci] = formula
		return nil
	}
	row, err := strconv.Atoi(target)
	if err != nil || row < 1 || row > len(sheet.Rows) {
		return fmt.Errorf("set_formula: target должен быть \"totals\" или номером существующей строки, получено %q", op.Target)
	}
	sheet.Rows[row-1][ci] = formula
	return nil
}

// refPart is one "$?LETTERS$?DIGITS" cell coordinate, e.g. "B3000" or
// "$B$3000" — the half of a reference a sheet qualifier never repeats onto
// (Excel's 'Траты'!B2:B50 means "sheet Траты, range B2:B50", not "B2 on
// Траты and B50 on the current sheet"), so it must be parsed as the second
// half of a whole range, never matched for a sheet qualifier on its own.
const refPart = `\$?[A-Za-z]{1,3}\$?\d+`

// cellRefRe matches one whole reference or range — group 1 is an optional
// sheet qualifier ('Траты'! or Траты!, in either order of quoting), group 2
// the first coordinate, group 3 the second coordinate when the match is a
// ":"-range. Matching qualifier+range as a single unit (rather than each
// coordinate on its own) is what lets rewriteWorkbookFormulas tell a foreign
// range like 'Траты'!B2:B3001 apart from the current sheet's own B2:B3001 —
// a per-coordinate regex would see the qualifier attached to B2 only and
// then "unqualified" B3001 immediately after it, and could wrongly rewrite
// a foreign range's end row just because it numerically matches this
// sheet's own old last row.
var cellRefRe = regexp.MustCompile(`('[^']*'!|[A-Za-zА-Яа-яЁё_][A-Za-zА-Яа-яЁё0-9_.]*!)?(` + refPart + `)(?::(` + refPart + `))?`)

// refPartRe splits one refPart match back into its "$", letters, "$", digits
// pieces so rewriteWorkbookFormulas can change only the row number.
var refPartRe = regexp.MustCompile(`^(\$?)([A-Za-z]{1,3})(\$?)(\d+)$`)

// rewriteRefRow changes ref's row number to newRow if (and only if) its
// current row number is exactly oldRow, preserving any "$" absolute markers
// and the column letters untouched.
func rewriteRefRow(ref string, oldRow, newRow int) string {
	sub := refPartRe.FindStringSubmatch(ref)
	if sub == nil {
		return ref
	}
	n, err := strconv.Atoi(sub[4])
	if err != nil || n != oldRow {
		return ref
	}
	return sub[1] + sub[2] + sub[3] + strconv.Itoa(newRow)
}

// rewriteWorkbookFormulas keeps formulas pointed at the data range after
// add_rows/delete_rows. Unqualified references belong to the formula's own
// sheet; qualified references are changed only when they name changedSheet.
// oldRowCount and newRowCount are data-row counts, so their last rendered
// rows are one greater because row 1 holds the header.
func rewriteWorkbookFormulas(spec *XlsxSpec, changedSheet string, oldRowCount, newRowCount int) {
	if oldRowCount == newRowCount {
		return
	}
	oldLastRow, newLastRow := oldRowCount+1, newRowCount+1
	for i := range spec.Sheets {
		sheet := &spec.Sheets[i]
		rewriteFormulaValues(sheet.Totals, sheet.Name, changedSheet, oldLastRow, newLastRow)
		for _, row := range sheet.Rows {
			rewriteFormulaValues(row, sheet.Name, changedSheet, oldLastRow, newLastRow)
		}
	}
}

func rewriteFormulaValues(values []any, formulaSheet, changedSheet string, oldLastRow, newLastRow int) {
	for i, v := range values {
		s, ok := v.(string)
		if !ok || !strings.HasPrefix(strings.TrimSpace(s), "=") {
			continue
		}
		values[i] = rewriteFormulaReferences(s, formulaSheet, changedSheet, oldLastRow, newLastRow)
	}
}

func rewriteFormulaReferences(formula, formulaSheet, changedSheet string, oldLastRow, newLastRow int) string {
	return cellRefRe.ReplaceAllStringFunc(formula, func(m string) string {
		sub := cellRefRe.FindStringSubmatch(m)
		qualifier, ref1, ref2 := sub[1], sub[2], sub[3]
		if qualifier == "" {
			if !strings.EqualFold(formulaSheet, changedSheet) {
				return m
			}
		} else if !strings.EqualFold(sheetNameFromQualifier(qualifier), changedSheet) {
			return m
		}
		ref1 = rewriteRefRow(ref1, oldLastRow, newLastRow)
		if ref2 == "" {
			return qualifier + ref1
		}
		return qualifier + ref1 + ":" + rewriteRefRow(ref2, oldLastRow, newLastRow)
	})
}

func sheetNameFromQualifier(qualifier string) string {
	name := strings.TrimSuffix(qualifier, "!")
	if len(name) >= 2 && name[0] == '\'' && name[len(name)-1] == '\'' {
		return strings.ReplaceAll(name[1:len(name)-1], "''", "'")
	}
	return name
}
