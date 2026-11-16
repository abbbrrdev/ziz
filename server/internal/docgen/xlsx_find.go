package docgen

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MaxFindMatches caps how many matching rows FindRows returns — задача 30
// доработка: doc_find exists so a model edits a big table by row number
// instead of resending it, so the result itself must stay small too.
const MaxFindMatches = 20

// RowMatch is one row FindRows reports back: Row is 1-based and counts data
// rows only (matching CellPatch.Row/XlsxPatchOp's row-number fields), so the
// model can feed it straight into update_cells/delete_rows/set_formula.
type RowMatch struct {
	Row    int   `json:"row"`
	Values []any `json:"values"`
}

// FindRows searches one sheet for query, either in a single named column or
// across every column. Text/date cells match by case-insensitive substring;
// number/money_kzt/percent cells match by parsed numeric equality (not
// substring — "по значению", задача 30 доработка), so a query of "15" does
// not match a stored 150000. Formula cells ("=..." strings) are never
// treated as data to search. It returns up to MaxFindMatches rows plus the
// true total match count, so the model knows whether it saw everything.
func FindRows(spec XlsxSpec, sheetName, query, column string) ([]RowMatch, int, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, 0, fmt.Errorf("нужен запрос (query)")
	}
	idx, err := findSheetIndex(&spec, sheetName)
	if err != nil {
		return nil, 0, err
	}
	sheet := spec.Sheets[idx]

	colIdx := -1
	if strings.TrimSpace(column) != "" {
		ci, err := findColumnIndex(&sheet, column)
		if err != nil {
			return nil, 0, err
		}
		colIdx = ci
	}

	var matches []RowMatch
	total := 0
	for r, row := range sheet.Rows {
		matched := false
		if colIdx >= 0 {
			matched = cellMatchesQuery(row[colIdx], sheet.Columns[colIdx].Type, query)
		} else {
			for c, val := range row {
				if cellMatchesQuery(val, sheet.Columns[c].Type, query) {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		total++
		if len(matches) < MaxFindMatches {
			matches = append(matches, RowMatch{Row: r + 1, Values: append([]any{}, row...)})
		}
	}
	return matches, total, nil
}

func cellMatchesQuery(val any, colType ColumnType, query string) bool {
	if s, ok := val.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "=") {
		return false
	}
	switch colType {
	case ColNumber, ColMoneyKZT, ColPercent:
		qf, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(query), ",", "."), 64)
		if err != nil {
			return false
		}
		vf, ok := toFloat(val)
		if !ok {
			return false
		}
		return math.Abs(vf-qf) < 1e-9
	default:
		return strings.Contains(strings.ToLower(fmt.Sprint(val)), strings.ToLower(query))
	}
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}
