package docgen

import "fmt"

type BlockType string

const (
	BlockHeading   BlockType = "heading"
	BlockParagraph BlockType = "paragraph"
	BlockBullets   BlockType = "bullet_list"
	BlockNumbered  BlockType = "numbered_list"
	BlockTable     BlockType = "table"
	BlockChecklist BlockType = "checklist"
	BlockPageBreak BlockType = "page_break"
)

// Table is a simple grid: Header labels the first (bold, shaded) row; Rows
// are plain text cells — this is a document table, not a spreadsheet, so
// there are no formulas or typed columns here.
type Table struct {
	Header []string   `json:"header"`
	Rows   [][]string `json:"rows"`
}

// Block is one piece of document flow, in order. Which fields apply depends
// on Type: heading/paragraph use Text, bullet_list/numbered_list use Items,
// checklist uses Items+Checked, table uses Table, page_break uses nothing.
type Block struct {
	Type    BlockType `json:"type"`
	Level   int       `json:"level,omitempty"` // heading: 1-3
	Text    string    `json:"text,omitempty"`
	Items   []string  `json:"items,omitempty"`
	Checked []bool    `json:"checked,omitempty"` // checklist only, aligned to Items
	Table   *Table    `json:"table,omitempty"`
	// Align overrides the paragraph's horizontal alignment: "", "left"
	// (default), "center", or "right" — heading/paragraph only, used by
	// задача 46 п.5 to resemble a PDF template's layout (header right,
	// title centered) when there's no template docx to clone styles from.
	Align string `json:"align,omitempty"`
	// TabRight, on a paragraph, renders Text on the left and TabRight at
	// the page's right margin on the same line (a right tab stop) —
	// задача 46 п.5's "подписи табом вправо".
	TabRight string `json:"tab_right,omitempty"`
}

type DocxSpec struct {
	Blocks []Block `json:"blocks"`
}

func validateDocx(s DocxSpec) error {
	if len(s.Blocks) == 0 {
		return fmt.Errorf("нужен хотя бы один блок текста")
	}
	if len(s.Blocks) > MaxDocxBlocks {
		return fmt.Errorf("слишком много блоков (%d), максимум %d", len(s.Blocks), MaxDocxBlocks)
	}
	estimatedLines := 0.0
	for i, b := range s.Blocks {
		switch b.Type {
		case BlockHeading:
			if b.Level < 1 || b.Level > 3 {
				return fmt.Errorf("блок %d: заголовок должен быть уровня 1-3", i+1)
			}
			if b.Text == "" {
				return fmt.Errorf("блок %d: у заголовка нет текста", i+1)
			}
			estimatedLines += 2
		case BlockParagraph:
			if b.Text == "" {
				return fmt.Errorf("блок %d: пустой абзац", i+1)
			}
			estimatedLines += float64(len(b.Text))/90 + 1
		case BlockBullets, BlockNumbered:
			if len(b.Items) == 0 {
				return fmt.Errorf("блок %d: список без пунктов", i+1)
			}
			estimatedLines += float64(len(b.Items))
		case BlockChecklist:
			if len(b.Items) == 0 {
				return fmt.Errorf("блок %d: чек-лист без пунктов", i+1)
			}
			if b.Checked != nil && len(b.Checked) != len(b.Items) {
				return fmt.Errorf("блок %d: checked должен быть той же длины, что items, или пустым", i+1)
			}
			estimatedLines += float64(len(b.Items))
		case BlockTable:
			if b.Table == nil || len(b.Table.Header) == 0 {
				return fmt.Errorf("блок %d: таблица без заголовка", i+1)
			}
			if len(b.Table.Rows) > MaxTableRows {
				return fmt.Errorf("блок %d: слишком много строк в таблице (%d), максимум %d", i+1, len(b.Table.Rows), MaxTableRows)
			}
			for r, row := range b.Table.Rows {
				if len(row) != len(b.Table.Header) {
					return fmt.Errorf("блок %d, строка таблицы %d: %d значений, а колонок %d", i+1, r+1, len(row), len(b.Table.Header))
				}
			}
			estimatedLines += float64(len(b.Table.Rows)+1) * 1.3
		case BlockPageBreak:
			estimatedLines += 45 // forces the next block onto a new page in the estimate too
		default:
			return fmt.Errorf("блок %d: неизвестный тип %q", i+1, b.Type)
		}
	}
	// ~45 lines per A4 page with our margins/font is a rough but serviceable estimate.
	if pages := estimatedLines / 45; pages > MaxDocxPages {
		return fmt.Errorf("документ получится примерно на %.0f страниц, максимум %d — сократи текст или раздели на несколько файлов", pages, MaxDocxPages)
	}
	return nil
}
