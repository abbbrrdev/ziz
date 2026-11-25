package invoice

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/invoice/prompts"
)

// mustLoadPrompt reads one of prompts/*.md at package init — a read error
// here means a broken build, not a runtime condition.
func mustLoadPrompt(file string) string {
	b, err := prompts.Files.ReadFile(file)
	if err != nil {
		panic("invoice/prompts: " + file + ": " + err.Error())
	}
	return strings.TrimRight(string(b), "\n")
}

// LLM is the ordinary tool-calling model interface — redeclared here (same
// shape as internal/desktop.LLM) so this package doesn't import
// internal/desktop; the two are structurally identical, so a caller's
// desktop.LLM value satisfies this parameter directly.
type LLM interface {
	Create(ctx context.Context, req claude.Request) (*claude.Response, error)
}

// ExtractWithModel is задача 46 доводка п.2's primary extraction path: one
// isolated call (no history, no other tools — the caller passes it a
// plain LLM client, not a chat Agent) against a strict schema. The model
// reads real-world layouts (multi-line tables, label-then-value-on-the-
// next-line, textual dates) far better than any regex could; the caller
// is expected to run CheckLineArithmetic/CheckTotal/CheckVAT/
// CheckNumbersInText on the result afterward — this function only parses
// what the model said, it does not validate it.
func ExtractWithModel(ctx context.Context, llm LLM, model, pdfText string) (Invoice, error) {
	resp, err := llm.Create(ctx, claude.Request{
		Model: model, MaxTokens: 1500,
		System:   []claude.Block{{Type: "text", Text: extractSystem}},
		Messages: []claude.Message{claude.UserText("Invoice text (lines may have been reordered when extracted from the PDF):\n\n" + pdfText)},
		Tools:    []claude.Tool{{Name: "extract_invoice", Description: "Структурные данные, реально присутствующие в тексте счёта.", InputSchema: json.RawMessage(extractSchema)}},
	})
	if err != nil {
		return Invoice{}, err
	}
	for _, b := range resp.Content {
		if b.Type != "tool_use" || b.Name != "extract_invoice" {
			continue
		}
		var out modelInvoice
		if err := json.Unmarshal(b.Input, &out); err != nil {
			return Invoice{}, err
		}
		return out.toInvoice(), nil
	}
	return Invoice{}, errors.New("модель не вызвала extract_invoice")
}

var extractSystem = mustLoadPrompt("extract.md")

const extractSchema = `{"type":"object","required":["supplier","buyer","items","total"],"properties":{
	"supplier":{"type":"string"},
	"supplier_bin":{"type":"string"},
	"buyer":{"type":"string"},
	"buyer_bin":{"type":"string"},
	"number":{"type":"string"},
	"date":{"type":"string"},
	"items":{"type":"array","items":{"type":"object","properties":{
		"name":{"type":"string"},
		"qty":{"type":"number"},
		"unit":{"type":"string"},
		"price":{"type":"number"},
		"sum":{"type":"number"}
	}}},
	"total":{"type":"number"},
	"nds":{"type":"number"},
	"stavka_nds":{"type":"number","description":"ставка НДС в процентах, например 16"},
	"summa_propisyu":{"type":"string"}
}}`

// modelInvoice mirrors extractSchema's field names exactly (Russian, per
// задача 46 доводка п.2's own spec: "поставщик, покупатель с БИН, номер,
// дата, позиции[наименование, кол-во, ед., цена, сумма], итого, ндс,
// ставка_ндс, сумма_прописью") — kept separate from Invoice (English,
// this package's own convention) rather than retrofitting json tags onto
// it, since Invoice is also written to directly by ParseText/EnsureVAT.
type modelInvoice struct {
	Supplier     string          `json:"supplier"`
	SupplierBIN  string          `json:"supplier_bin"`
	Buyer        string          `json:"buyer"`
	BuyerBIN     string          `json:"buyer_bin"`
	Number       string          `json:"number"`
	Date         string          `json:"date"`
	Items        []modelLineItem `json:"items"`
	Total        float64         `json:"total"`
	VAT          float64         `json:"nds"`
	VATRatePct   float64         `json:"stavka_nds"`
	TotalInWords string          `json:"summa_propisyu"`
}

type modelLineItem struct {
	Name  string  `json:"name"`
	Qty   float64 `json:"qty"`
	Unit  string  `json:"unit"`
	Price float64 `json:"price"`
	Sum   float64 `json:"sum"`
}

func (m modelInvoice) toInvoice() Invoice {
	inv := Invoice{
		Supplier: m.Supplier, SupplierBIN: m.SupplierBIN,
		Buyer: m.Buyer, BuyerBIN: m.BuyerBIN,
		Number: m.Number, Date: m.Date,
		Total: m.Total, VAT: m.VAT, VATRate: m.VATRatePct,
		TotalInWords: m.TotalInWords,
	}
	for _, it := range m.Items {
		inv.Items = append(inv.Items, LineItem{Name: it.Name, Qty: it.Qty, Unit: it.Unit, Price: it.Price, Sum: it.Sum})
	}
	return inv
}
