package research

import (
	"fmt"

	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/i18n"
)

// ToDocxSpec turns a Report into задача 30's docgen.DocxSpec — the only
// place this package touches internal/docgen, and only its types (no
// rendering/storage: that stays internal/app's job via doc_create). The
// model's own text (r.Summary, sr.Answer, …) already follows the person's
// language on its own; only the fixed headings/fallbacks/disclaimer around
// it need r.Lang (internal/i18n).
func (r Report) ToDocxSpec() *docgen.DocxSpec {
	var blocks []docgen.Block
	blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 1, Text: r.Title})
	if r.Partial {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph,
			Text: i18n.T(r.Lang, "research.partial_report_notice")})
	}
	blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: i18n.T(r.Lang, "research.heading_summary")})
	blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: nonEmpty(r.Summary, i18n.T(r.Lang, "research.summary_missing"))})

	if len(r.TableHeaders) > 0 {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: i18n.T(r.Lang, "research.heading_comparison")})
		blocks = append(blocks, docgen.Block{Type: docgen.BlockTable, Table: &docgen.Table{Header: r.TableHeaders, Rows: r.TableRows}})
		if r.ComparisonNote != "" {
			blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: r.ComparisonNote})
		}
	}

	for _, sr := range r.Subreports {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: sr.Question})
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: nonEmpty(sr.Answer, i18n.T(r.Lang, "research.answer_missing"))})
		if sr.Contradictions != "" {
			blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: i18n.T(r.Lang, "research.contradiction_prefix", sr.Contradictions)})
		}
	}

	if len(r.Sources) > 0 {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: i18n.T(r.Lang, "research.heading_sources")})
		items := make([]string, len(r.Sources))
		for i, s := range r.Sources {
			items[i] = fmt.Sprintf("[%d] %s — %s", s.N, nonEmpty(s.Title, s.URL), s.URL)
		}
		blocks = append(blocks, docgen.Block{Type: docgen.BlockNumbered, Items: items})
	}

	if r.Sensitive {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: i18n.T(r.Lang, "research.sensitive_disclaimer")})
	}
	return &docgen.DocxSpec{Blocks: blocks}
}

// ChatSummary is задача 34's "5-7 строк вывода прямо в чат" — the same
// summary text the report leads with, plus a short line about sources/
// partial status so the chat message isn't just a bare paste of the docx.
func (r Report) ChatSummary() string {
	s := r.Summary
	if r.Partial {
		s += i18n.T(r.Lang, "research.chat_partial_notice")
	}
	return s
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
