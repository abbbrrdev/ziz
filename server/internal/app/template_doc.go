package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/googledocs"
)

// docxContentBlocks (задача 46 п.5) decides the generated document's
// paragraph order — header, heading, body, signature — shared by both the
// plain and PDF-approximated .docx layouts and by the position-based
// docx-style clone below.
func docxContentBlocks(doc desktop.GeneratedDoc) []string {
	var texts []string
	if doc.HeaderRight != "" {
		texts = append(texts, doc.HeaderRight)
	}
	if doc.Heading != "" {
		texts = append(texts, doc.Heading)
	}
	texts = append(texts, doc.Body...)
	return texts
}

// templateDocGenerator (задача 46 п.4) writes a new document's content
// from the template's own text plus facts verified in code — one model
// call, no tools, no chat history, same spirit as IsolatedAnswer (round
// 4) but narrower still: it can't call anything, it only writes text.
type templateDocGenerator struct {
	llm   desktop.LLM
	model string
}

const templateGenSystem = `Тебе дали текст документа-образца и проверенные факты из другого документа (например счёта на оплату). Напиши НОВЫЙ документ в той же структуре и стиле, что образец — та же шапка-адресат, заголовок, тело, подписи — подставив факты и формулировки по смыслу, а не механически копируя слова образца, если они не подходят (например «регенерация», если в фактах другая услуга, а не слово из образца).
Используй только переданные факты — никогда не выдумывай и не угадывай цифры, даты, названия. Если в теле текста упоминаешь итоговую сумму — она должна быть РОВНО той, что в фактах (total), без изменений; total_amount в ответе — то же число.
Пиши суммы в формате «22 500 (двадцать две тысячи пятьсот) тенге» — цифрами с пробелом между тысячами, затем сумма прописью в скобках, затем «тенге»; используй total_in_words из фактов для текста в скобках, не переводи число в слова сам. Если в фактах есть НДС — упомяни его отдельной фразой вида «в том числе НДС — 3 103,45 тенге». Итоговую строку пиши отдельным абзацем «Итого: 22 500 (двадцать две тысячи пятьсот) тенге» (с реальными числами из фактов, не этот пример).
header_right/signature_left/signature_right — скопируй адресата и подписи ИЗ ОБРАЗЦА БЕЗ ИЗМЕНЕНИЙ (имена, должности, инициалы — не твои факты, их не нужно подставлять).
template_organization — для какой организации составлен образец (её адресат/шапка) — только для внутренней проверки, не для текста документа.
Отвечай только одним вызовом инструмента generate_doc, без пояснений.`

const templateGenSchema = `{"type":"object","required":["title","heading","body"],"properties":{
	"title":{"type":"string","description":"короткое название документа для файла"},
	"header_right":{"type":"string","description":"шапка-адресат, если есть в образце"},
	"heading":{"type":"string","description":"заголовок документа, например СЛУЖЕБНАЯ ЗАПИСКА"},
	"body":{"type":"array","items":{"type":"string"},"description":"абзацы тела документа, по порядку"},
	"signature_left":{"type":"string"},
	"signature_right":{"type":"string"},
	"template_organization":{"type":"string"},
	"total_amount":{"type":"number","description":"итоговая сумма, упомянутая в body, если есть; иначе 0"}
}}`

func (g *templateDocGenerator) Generate(ctx context.Context, templateText string, facts map[string]any) (desktop.GeneratedDoc, error) {
	factsJSON, err := json.Marshal(facts)
	if err != nil {
		return desktop.GeneratedDoc{}, err
	}
	resp, err := g.llm.Create(ctx, claude.Request{
		Model: g.model, MaxTokens: 1500,
		System: []claude.Block{{Type: "text", Text: templateGenSystem}},
		Messages: []claude.Message{claude.UserText(
			"Текст образца:\n" + templateText + "\n\nПроверенные факты (JSON):\n" + string(factsJSON))},
		Tools: []claude.Tool{{Name: "generate_doc", Description: "Готовый текст нового документа по образцу.", InputSchema: json.RawMessage(templateGenSchema)}},
	})
	if err != nil {
		return desktop.GeneratedDoc{}, err
	}
	for _, b := range resp.Content {
		if b.Type != "tool_use" || b.Name != "generate_doc" {
			continue
		}
		var out struct {
			Title                string   `json:"title"`
			HeaderRight          string   `json:"header_right"`
			Heading              string   `json:"heading"`
			Body                 []string `json:"body"`
			SignatureLeft        string   `json:"signature_left"`
			SignatureRight       string   `json:"signature_right"`
			TemplateOrganization string   `json:"template_organization"`
			TotalAmount          float64  `json:"total_amount"`
		}
		if err := json.Unmarshal(b.Input, &out); err != nil {
			return desktop.GeneratedDoc{}, err
		}
		return desktop.GeneratedDoc{
			Title: out.Title, HeaderRight: out.HeaderRight, Heading: out.Heading, Body: out.Body,
			SignatureLeft: out.SignatureLeft, SignatureRight: out.SignatureRight,
			TemplateOrganization: out.TemplateOrganization, TotalAmount: out.TotalAmount,
		}, nil
	}
	return desktop.GeneratedDoc{}, errors.New("модель не вызвала generate_doc")
}

// templateDocCreator (задача 46 п.5) creates the generated document —
// a Google Doc through the owner's connected account when possible, a
// plain .docx otherwise (no attempt to clone the template's exact
// styles — see docs/architecture/desktop.md).
type templateDocCreator struct {
	google *google.Service
	docs   *googledocs.Client
}

func (c *templateDocCreator) CreateGoogleDoc(ctx context.Context, owner string, doc desktop.GeneratedDoc) (string, error) {
	if c.google == nil {
		return "", errors.New("Google не настроен на сервере")
	}
	if owner == "" {
		return "", errors.New("компьютер не привязан ни к одному человеку — нет доступа к его Google")
	}
	token, err := c.google.Token(ctx, owner)
	if err != nil {
		return "", err
	}
	id, err := c.docs.Create(ctx, token, doc.Title)
	if err != nil {
		return "", err
	}
	if err := c.docs.Fill(ctx, token, id, googledocs.Doc{
		Title: doc.Title, HeaderRight: doc.HeaderRight, Heading: doc.Heading, Body: doc.Body,
		SignatureLeft: doc.SignatureLeft, SignatureRight: doc.SignatureRight,
	}); err != nil {
		return "", err
	}
	return googledocs.URL(id), nil
}

// CreateDocxBytes is задача 46 п.5's .docx fallback: when the template
// itself is a .docx, clone its own paragraph formatting (templateData's
// styles, substituting only the text); otherwise approximate a PDF
// template's typical layout — header right-aligned, title centered,
// signatures on a tabbed line.
func (c *templateDocCreator) CreateDocxBytes(doc desktop.GeneratedDoc, templateData []byte, templateName string) ([]byte, error) {
	texts := docxContentBlocks(doc)
	sigLeft, sigRight := strings.TrimSpace(doc.SignatureLeft), strings.TrimSpace(doc.SignatureRight)
	if sig := strings.TrimSpace(sigLeft + "    " + sigRight); sig != "" {
		texts = append(texts, sig)
	}
	if len(texts) == 0 {
		return nil, errors.New("пустой документ")
	}

	if strings.HasSuffix(strings.ToLower(templateName), ".docx") {
		if styles, serr := docgen.ExtractDocxParagraphStyles(templateData); serr == nil {
			if cloned, cerr := docgen.CloneDocxStyle(templateData, styles, texts); cerr == nil {
				return cloned, nil
			}
		}
		// Cloning the template's own styles failed (an unusual .docx shape,
		// say) — fall through to the plain PDF-style approximation below
		// rather than failing the whole document.
	}

	var blocks []docgen.Block
	if doc.HeaderRight != "" {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: doc.HeaderRight, Align: "right"})
	}
	if doc.Heading != "" {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockHeading, Level: 1, Text: doc.Heading, Align: "center"})
	}
	for _, p := range doc.Body {
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: p})
	}
	switch {
	case sigLeft != "" && sigRight != "":
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: sigLeft, TabRight: sigRight})
	case sigLeft != "" || sigRight != "":
		blocks = append(blocks, docgen.Block{Type: docgen.BlockParagraph, Text: sigLeft + sigRight})
	}
	if len(blocks) == 0 {
		return nil, errors.New("пустой документ")
	}
	return docgen.RenderDocx(docgen.DocxSpec{Blocks: blocks}, doc.Title)
}
