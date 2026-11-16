package docgen

import (
	"fmt"
	"strings"
)

// ColumnType picks the Excel number format and default width for a column.
// Formula cells (a string value starting with "=") ignore the type's number
// format in favor of whatever the formula itself produces.
type ColumnType string

const (
	ColText     ColumnType = "text"
	ColNumber   ColumnType = "number"
	ColMoneyKZT ColumnType = "money_kzt"
	ColDate     ColumnType = "date"
	ColPercent  ColumnType = "percent"
)

// Column describes one spreadsheet column: header text, cell type and an
// optional explicit width (Excel column-width units; 0 means "pick a sane
// default for Type").
type Column struct {
	Name  string     `json:"name"`
	Type  ColumnType `json:"type"`
	Width float64    `json:"width,omitempty"`
}

// Chart is an optional simple bar/pie chart over an existing sheet's data.
// Columns are 1-based indexes into Sheet.Columns; the category column holds
// labels (usually text) and the value column holds the numbers to plot.
type Chart struct {
	Type           string `json:"type"` // "bar" | "pie"
	Title          string `json:"title,omitempty"`
	CategoryColumn int    `json:"category_column"`
	ValueColumn    int    `json:"value_column"`
}

// Sheet is one tab. Rows holds one []any per data row, aligned to Columns;
// a string cell beginning with "=" is written as a real Excel formula
// (SetCellFormula), never computed in Go first. Totals is an optional final
// row, most useful as SUM/AVERAGE/SUMIF formulas over the data range.
type Sheet struct {
	Name    string   `json:"name"`
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
	Totals  []any    `json:"totals,omitempty"`
	Chart   *Chart   `json:"chart,omitempty"`
}

type XlsxSpec struct {
	Sheets []Sheet `json:"sheets"`
}

func validateXlsx(s XlsxSpec) error {
	if len(s.Sheets) == 0 {
		return fmt.Errorf("нужен хотя бы один лист")
	}
	if len(s.Sheets) > MaxSheets {
		return fmt.Errorf("слишком много листов (%d), максимум %d — объедини данные или разбей на несколько файлов", len(s.Sheets), MaxSheets)
	}
	names := map[string]bool{}
	for i, sheet := range s.Sheets {
		name := strings.TrimSpace(sheet.Name)
		if name == "" {
			return fmt.Errorf("у листа %d нет названия", i+1)
		}
		if names[strings.ToLower(name)] {
			return fmt.Errorf("два листа называются одинаково: %q", name)
		}
		names[strings.ToLower(name)] = true
		if len(sheet.Columns) == 0 {
			return fmt.Errorf("у листа %q нет колонок", name)
		}
		if len(sheet.Columns) > MaxColumnsPerRow {
			return fmt.Errorf("у листа %q слишком много колонок (%d), максимум %d", name, len(sheet.Columns), MaxColumnsPerRow)
		}
		for _, c := range sheet.Columns {
			switch c.Type {
			case ColText, ColNumber, ColMoneyKZT, ColDate, ColPercent:
			default:
				return fmt.Errorf("лист %q: неизвестный тип колонки %q (ожидается text, number, money_kzt, date или percent)", name, c.Type)
			}
		}
		if len(sheet.Rows) > MaxRowsPerSheet {
			return fmt.Errorf("на листе %q слишком много строк (%d), максимум %d", name, len(sheet.Rows), MaxRowsPerSheet)
		}
		for r, row := range sheet.Rows {
			if len(row) != len(sheet.Columns) {
				return fmt.Errorf("лист %q, строка %d: %d значений, а колонок %d", name, r+1, len(row), len(sheet.Columns))
			}
		}
		if sheet.Totals != nil && len(sheet.Totals) != len(sheet.Columns) {
			return fmt.Errorf("лист %q: итоговая строка должна иметь %d значений (по одному на колонку)", name, len(sheet.Columns))
		}
		if sheet.Chart != nil {
			ch := sheet.Chart
			if ch.Type != "bar" && ch.Type != "pie" {
				return fmt.Errorf("лист %q: тип графика должен быть bar или pie", name)
			}
			if ch.CategoryColumn < 1 || ch.CategoryColumn > len(sheet.Columns) || ch.ValueColumn < 1 || ch.ValueColumn > len(sheet.Columns) {
				return fmt.Errorf("лист %q: график ссылается на несуществующую колонку", name)
			}
		}
	}
	return nil
}
