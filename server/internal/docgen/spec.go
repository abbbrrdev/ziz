// Package docgen renders real .xlsx/.docx/.pptx files from a structured
// JSON spec (задача 30). It knows nothing about chat, storage or HTTP —
// RenderXlsx/RenderDocx/RenderPptx are pure functions of a Spec, so they can
// be unit-tested by reopening the produced bytes.
package docgen

import (
	"errors"
	"fmt"
)

// Kind picks which of Spec's three payloads is active.
type Kind string

const (
	Xlsx Kind = "xlsx"
	Docx Kind = "docx"
	Pptx Kind = "pptx"
)

// Limits match задача 30's "понятное сообщение при превышении" — Validate
// returns one of these as a plain Russian sentence, never a silent truncation.
const (
	MaxSheets          = 20
	MaxRowsPerSheet    = 5000
	MaxColumnsPerRow   = 50
	MaxDocxBlocks      = 2000
	MaxDocxPages       = 50
	MaxTableRows       = 500
	MaxPptxSlides      = 30
	MaxBulletsPerSlide = 6
	MaxFileBytes       = 10 << 20
)

// Spec is the one structure stored per document (внутренний spec, задача 30).
// Exactly one of Xlsx/Docx/Pptx must be set, matching Kind.
type Spec struct {
	Kind Kind      `json:"kind"`
	Xlsx *XlsxSpec `json:"xlsx,omitempty"`
	Docx *DocxSpec `json:"docx,omitempty"`
	Pptx *PptxSpec `json:"pptx,omitempty"`
}

// Validate checks structural limits before any rendering is attempted, so a
// caller can show one clear Russian sentence instead of a half-built file.
func Validate(s Spec) error {
	switch s.Kind {
	case Xlsx:
		if s.Xlsx == nil {
			return errors.New("для xlsx нужен список листов (xlsx.sheets)")
		}
		return validateXlsx(*s.Xlsx)
	case Docx:
		if s.Docx == nil {
			return errors.New("для docx нужен список блоков (docx.blocks)")
		}
		return validateDocx(*s.Docx)
	case Pptx:
		if s.Pptx == nil {
			return errors.New("для pptx нужен список слайдов (pptx.slides)")
		}
		return validatePptx(*s.Pptx)
	default:
		return fmt.Errorf("неизвестный тип документа %q: ожидается xlsx, docx или pptx", s.Kind)
	}
}
