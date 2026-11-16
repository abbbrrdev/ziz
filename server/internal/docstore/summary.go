package docstore

import (
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/docgen"
)

// ruPlural picks the Russian plural form for a count — Ziz's user-facing
// text is always Russian (see CLAUDE.md), and "3 листы"/"5 слайд" read as
// obviously broken to a Russian speaker, unlike an English-only "N items".
func ruPlural(n int, one, few, many string) string {
	mod10, mod100 := n%10, n%100
	switch {
	case mod100 >= 11 && mod100 <= 14:
		return many
	case mod10 == 1:
		return one
	case mod10 >= 2 && mod10 <= 4:
		return few
	default:
		return many
	}
}

// summarize produces the short clause after the filename in Ziz's "Готово: …"
// reply — задача 30's example is "3 листа, итог по категориям".
func summarize(spec docgen.Spec) string {
	switch spec.Kind {
	case docgen.Xlsx:
		return summarizeXlsx(*spec.Xlsx)
	case docgen.Docx:
		return summarizeDocx(*spec.Docx)
	case docgen.Pptx:
		return summarizePptx(*spec.Pptx)
	default:
		return ""
	}
}

func summarizeXlsx(s docgen.XlsxSpec) string {
	n := len(s.Sheets)
	parts := []string{fmt.Sprintf("%d %s", n, ruPlural(n, "лист", "листа", "листов"))}
	hasChart, hasTotals := false, false
	for _, sh := range s.Sheets {
		if sh.Chart != nil {
			hasChart = true
		}
		if sh.Totals != nil {
			hasTotals = true
		}
	}
	if hasTotals {
		parts = append(parts, "итоговая строка с формулами")
	}
	if hasChart {
		parts = append(parts, "график")
	}
	return strings.Join(parts, ", ")
}

func summarizeDocx(s docgen.DocxSpec) string {
	n := len(s.Blocks)
	parts := []string{fmt.Sprintf("%d %s", n, ruPlural(n, "блок", "блока", "блоков"))}
	hasTable, hasChecklist := false, false
	for _, b := range s.Blocks {
		switch b.Type {
		case docgen.BlockTable:
			hasTable = true
		case docgen.BlockChecklist:
			hasChecklist = true
		}
	}
	if hasChecklist {
		parts = append(parts, "чек-лист")
	}
	if hasTable {
		parts = append(parts, "таблица")
	}
	return strings.Join(parts, ", ")
}

func summarizePptx(s docgen.PptxSpec) string {
	n := len(s.Slides)
	return fmt.Sprintf("%d %s", n, ruPlural(n, "слайд", "слайда", "слайдов"))
}
