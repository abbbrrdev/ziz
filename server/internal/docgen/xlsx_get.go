package docgen

// MaxRowsForGet is how many data rows doc_get shows per sheet — задача 30
// доработка: a model editing a big table should see the shape (columns,
// totals, chart) and a sample of rows, not thousands of rows it would just
// have to re-send verbatim through doc_update. Use patch ops (ApplyXlsxPatch)
// for the actual edit instead.
const MaxRowsForGet = 20

// AbbreviatedSheet is one sheet as shown to the model by doc_get: Rows is
// capped at MaxRowsForGet, RowCount is the real total so the model knows
// whether it saw everything or only a sample.
type AbbreviatedSheet struct {
	Name     string   `json:"name"`
	Columns  []Column `json:"columns"`
	Rows     [][]any  `json:"rows"`
	RowCount int      `json:"row_count"`
	Totals   []any    `json:"totals,omitempty"`
	Chart    *Chart   `json:"chart,omitempty"`
}

// AbbreviateXlsx builds doc_get's view of an XlsxSpec. It is always applied
// (even for small sheets, where Rows ends up unmodified) so the model sees
// one consistent shape regardless of table size.
func AbbreviateXlsx(s XlsxSpec) []AbbreviatedSheet {
	out := make([]AbbreviatedSheet, len(s.Sheets))
	for i, sh := range s.Sheets {
		rows := sh.Rows
		if len(rows) > MaxRowsForGet {
			rows = rows[:MaxRowsForGet]
		}
		out[i] = AbbreviatedSheet{
			Name: sh.Name, Columns: sh.Columns, Rows: rows,
			RowCount: len(sh.Rows), Totals: sh.Totals, Chart: sh.Chart,
		}
	}
	return out
}
