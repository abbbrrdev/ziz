package docgenai

import "github.com/rauan/ziz/internal/docgen"

// Request is doc_generate's input — the main model passes only this; all
// actual content comes from the Model Deps.Generate is given.
type Request struct {
	Kind     docgen.Kind
	Topic    string
	Details  string
	Size     int // slides (pptx) / sections (docx) / sheets+rows hint (xlsx); 0 = default
	Audience string
	Language string // ru | kk | en; empty = detect from Topic/Details
}

// defaultSize returns Size, or a sane per-kind default when unset.
func (r Request) defaultSize() int {
	if r.Size > 0 {
		return r.Size
	}
	switch r.Kind {
	case docgen.Pptx:
		return 8
	case docgen.Docx:
		return 6
	case docgen.Xlsx:
		return 10
	default:
		return 8
	}
}

// pptxPlan/docxPlan/xlsxPlan are the plan step's strict JSON shapes. Field
// names are deliberately short and lower_snake_case: this is the schema the
// model itself fills in, not an internal Go convenience type.
type pptxPlan struct {
	Title  string `json:"title"`
	Slides []struct {
		Layout string `json:"layout"`
		Topic  string `json:"topic"`
	} `json:"slides"`
}

type docxPlan struct {
	Title    string `json:"title"`
	Sections []struct {
		Type  string `json:"type"`
		Topic string `json:"topic"`
	} `json:"sections"`
}

type xlsxPlan struct {
	Title  string `json:"title"`
	Sheets []struct {
		Name    string          `json:"name"`
		Topic   string          `json:"topic"`
		Columns []docgen.Column `json:"columns"`
	} `json:"sheets"`
}

// xlsxFill is the fill step's output for one sheet — Rows/Totals/Chart map
// straight onto docgen.Sheet once combined with the plan's Name/Columns.
type xlsxFill struct {
	Rows   [][]any       `json:"rows"`
	Totals []any         `json:"totals,omitempty"`
	Chart  *docgen.Chart `json:"chart,omitempty"`
}

// Result is what Generate hands back to the caller — a ready docgen.Spec
// plus the document title the plan step chose (doc_create/doc_update take
// their own separate "title" argument, but doc_generate has none — the
// model picks it).
type Result struct {
	Title string
	Spec  docgen.Spec
}
