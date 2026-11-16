package research

import (
	"fmt"

	"github.com/rauan/ziz/internal/docgen"
)

// sensitiveDisclaimer is задача 34's required closing line for медицинская/
// юридическая/финансовая topics.
const sensitiveDisclaimer = "Это не консультация специалиста — для решений используй официальные источники или обратись к специалисту."

// ToDocxSpec turns a Report into задача 30's docgen.DocxSpec — the only
// place this package touches internal/docgen, and only its types (no
// rendering/storage: that stays internal/app's job via doc_create).
func (r Report) ToDocxSpec() *docgen.DocxSpec {
	var blocks []docgen.Block
	blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 1, Text: r.Title})
	if r.Partial {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph,
			Text: "⚠️ Это частичный отчёт — исследование не успело закончить все подвопросы за отведённое время."})
	}
	blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: "Краткий вывод"})
	blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: nonEmpty(r.Summary, "Вывод не получен.")})

	if len(r.TableHeaders) > 0 {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: "Сравнение"})
		blocks = append(blocks, docgen.Block{Type: docgen.BlockTable, Table: &docgen.Table{Header: r.TableHeaders, Rows: r.TableRows}})
		if r.ComparisonNote != "" {
			blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: r.ComparisonNote})
		}
	}

	for _, sr := range r.Subreports {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: sr.Question})
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: nonEmpty(sr.Answer, "Ответ не получен.")})
		if sr.Contradictions != "" {
			blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: "⚠️ Противоречие в источниках: " + sr.Contradictions})
		}
	}

	if len(r.Sources) > 0 {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 2, Text: "Источники"})
		items := make([]string, len(r.Sources))
		for i, s := range r.Sources {
			items[i] = fmt.Sprintf("[%d] %s — %s", s.N, nonEmpty(s.Title, s.URL), s.URL)
		}
		blocks = append(blocks, docgen.Block{Type: docgen.BlockNumbered, Items: items})
	}

	if r.Sensitive {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: sensitiveDisclaimer})
	}
	return &docgen.DocxSpec{Blocks: blocks}
}

// ChatSummary is задача 34's "5-7 строк вывода прямо в чат" — the same
// summary text the report leads with, plus a short line about sources/
// partial status so the chat message isn't just a bare paste of the docx.
func (r Report) ChatSummary() string {
	s := r.Summary
	if r.Partial {
		s += "\n\n⚠️ Не успел закончить все подвопросы за отведённое время — отчёт частичный."
	}
	return s
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
