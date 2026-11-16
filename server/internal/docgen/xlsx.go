package docgen

import (
	"fmt"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// RenderXlsx turns a validated XlsxSpec into real .xlsx bytes: frozen
// header row, autofilter, a "₸"-formatted money column (space-grouped
// thousands — the standard ru-RU/kk-KZ Excel display for "#,##0"), formula
// cells written as actual Excel formulas (never pre-computed in Go) and an
// optional bar/pie chart. Call Validate first; RenderXlsx re-validates
// defensively but its errors are not as specific.
func RenderXlsx(spec XlsxSpec) ([]byte, error) {
	if err := validateXlsx(spec); err != nil {
		return nil, err
	}
	f := excelize.NewFile()
	defer f.Close()

	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"1F5BFF"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, fmt.Errorf("стиль заголовка: %w", err)
	}
	totalStyle, err := f.NewStyle(&excelize.Style{
		Font:   &excelize.Font{Bold: true},
		Border: []excelize.Border{{Type: "top", Color: "1F5BFF", Style: 2}},
	})
	if err != nil {
		return nil, fmt.Errorf("стиль итогов: %w", err)
	}

	for i, sheet := range spec.Sheets {
		name := sanitizeSheetName(sheet.Name)
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return nil, fmt.Errorf("лист %q: %w", name, err)
			}
		} else if _, err := f.NewSheet(name); err != nil {
			return nil, fmt.Errorf("лист %q: %w", name, err)
		}
		if err := renderSheet(f, name, sheet, headerStyle, totalStyle); err != nil {
			return nil, fmt.Errorf("лист %q: %w", name, err)
		}
	}
	f.SetActiveSheet(0)

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("собрать xlsx: %w", err)
	}
	if buf.Len() > MaxFileBytes {
		return nil, fmt.Errorf("файл получился больше 10 МБ (%d МБ) — сократи данные", buf.Len()>>20)
	}
	return buf.Bytes(), nil
}

func renderSheet(f *excelize.File, name string, sheet Sheet, headerStyle, totalStyle int) error {
	lastCol, err := excelize.ColumnNumberToName(len(sheet.Columns))
	if err != nil {
		return err
	}

	for c, col := range sheet.Columns {
		cell, err := excelize.CoordinatesToCellName(c+1, 1)
		if err != nil {
			return err
		}
		if err := f.SetCellValue(name, cell, col.Name); err != nil {
			return err
		}
		if err := f.SetColWidth(name, cell[:len(cell)-1], cell[:len(cell)-1], columnWidth(col)); err != nil {
			return err
		}
	}
	if err := f.SetCellStyle(name, "A1", lastCol+"1", headerStyle); err != nil {
		return err
	}

	colStyles := make([]int, len(sheet.Columns))
	for c, col := range sheet.Columns {
		id, err := f.NewStyle(numFmtStyle(col.Type))
		if err != nil {
			return err
		}
		colStyles[c] = id
	}

	for r, row := range sheet.Rows {
		rowNum := r + 2 // header occupies row 1
		for c, val := range row {
			cell, err := excelize.CoordinatesToCellName(c+1, rowNum)
			if err != nil {
				return err
			}
			if err := setCell(f, name, cell, val, sheet.Columns[c].Type); err != nil {
				return fmt.Errorf("строка %d, колонка %d: %w", r+1, c+1, err)
			}
			if err := f.SetCellStyle(name, cell, cell, colStyles[c]); err != nil {
				return err
			}
		}
	}

	lastDataRow := len(sheet.Rows) + 1
	if sheet.Totals != nil {
		totalsRow := lastDataRow + 1
		for c, val := range sheet.Totals {
			cell, err := excelize.CoordinatesToCellName(c+1, totalsRow)
			if err != nil {
				return err
			}
			if err := setCell(f, name, cell, val, sheet.Columns[c].Type); err != nil {
				return fmt.Errorf("итоговая строка, колонка %d: %w", c+1, err)
			}
		}
		firstCell, _ := excelize.CoordinatesToCellName(1, totalsRow)
		lastCell, _ := excelize.CoordinatesToCellName(len(sheet.Columns), totalsRow)
		if err := f.SetCellStyle(name, firstCell, lastCell, totalStyle); err != nil {
			return err
		}
		lastDataRow = totalsRow
	}

	// Freeze the header row and enable the autofilter over the data range —
	// задача 30 requires both regardless of whether a totals row follows.
	if err := f.SetPanes(name, &excelize.Panes{Freeze: true, Split: false, XSplit: 0, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	filterRange := fmt.Sprintf("A1:%s%d", lastCol, max(lastDataRow, 1))
	if err := f.AutoFilter(name, filterRange, nil); err != nil {
		return err
	}

	if sheet.Chart != nil {
		if err := addSheetChart(f, name, sheet); err != nil {
			return err
		}
	}
	return nil
}

func setCell(f *excelize.File, sheet, cell string, val any, colType ColumnType) error {
	if s, ok := val.(string); ok {
		if trimmed := strings.TrimSpace(s); strings.HasPrefix(trimmed, "=") {
			// OOXML's <f> element holds the formula body without the leading
			// "=" Excel's UI shows; excelize does not strip it for us.
			return f.SetCellFormula(sheet, cell, strings.TrimPrefix(trimmed, "="))
		}
		if colType == ColDate && strings.TrimSpace(s) != "" {
			d, err := ParseDate(s)
			if err != nil {
				return fmt.Errorf("дата %q не в формате ГГГГ-ММ-ДД: %w", s, err)
			}
			return f.SetCellValue(sheet, cell, d)
		}
	}
	return f.SetCellValue(sheet, cell, val)
}

func columnWidth(col Column) float64 {
	if col.Width > 0 {
		return col.Width
	}
	switch col.Type {
	case ColDate:
		return 12
	case ColMoneyKZT, ColNumber, ColPercent:
		return 14
	default:
		return 22
	}
}

func numFmtStyle(t ColumnType) *excelize.Style {
	switch t {
	case ColMoneyKZT:
		// "," renders as the system/locale thousands separator; ru-RU and
		// kk-KZ Excel both show that as a space, giving "1 234 500 ₸".
		fmt := `#,##0" ₸"`
		return &excelize.Style{CustomNumFmt: &fmt}
	case ColPercent:
		return &excelize.Style{NumFmt: 10} // built-in "0.00%"
	case ColDate:
		return &excelize.Style{NumFmt: 15} // built-in "d-mmm-yy"-style date
	case ColNumber:
		fmt := `#,##0.##`
		return &excelize.Style{CustomNumFmt: &fmt}
	default:
		return &excelize.Style{}
	}
}

func addSheetChart(f *excelize.File, sheet string, s Sheet) error {
	catCol, _ := excelize.ColumnNumberToName(s.Chart.CategoryColumn)
	valCol, _ := excelize.ColumnNumberToName(s.Chart.ValueColumn)
	lastRow := len(s.Rows) + 1
	categories := fmt.Sprintf("%s!$%s$2:$%s$%d", sheet, catCol, catCol, lastRow)
	values := fmt.Sprintf("%s!$%s$2:$%s$%d", sheet, valCol, valCol, lastRow)
	valueName := s.Columns[s.Chart.ValueColumn-1].Name

	chartType := excelize.Col
	if s.Chart.Type == "pie" {
		chartType = excelize.Pie
	}
	anchorCol, _ := excelize.ColumnNumberToName(len(s.Columns) + 2)
	anchor := anchorCol + "2"
	return f.AddChart(sheet, anchor, &excelize.Chart{
		Type:  chartType,
		Title: []excelize.RichTextRun{{Text: s.Chart.Title}},
		Series: []excelize.ChartSeries{{
			Name:       valueName,
			Categories: categories,
			Values:     values,
			Fill:       excelize.Fill{Color: []string{"1F5BFF"}},
		}},
		Legend:    excelize.ChartLegend{Position: "bottom"},
		Dimension: excelize.ChartDimension{Width: 480, Height: 288},
	})
}

func sanitizeSheetName(name string) string {
	name = strings.TrimSpace(name)
	for _, bad := range []string{"/", "\\", "?", "*", "[", "]", ":"} {
		name = strings.ReplaceAll(name, bad, " ")
	}
	name = strings.TrimSpace(name)
	if len(name) > 31 {
		name = strings.TrimSpace(name[:31])
	}
	if name == "" {
		name = "Лист"
	}
	return name
}

// ParseDate accepts "YYYY-MM-DD" as used throughout the rest of Ziz and
// returns it as an Excel-native time.Time cell (so Date columns sort and
// format like real dates, not text).
func ParseDate(s string) (time.Time, error) {
	return time.Parse(time.DateOnly, s)
}
