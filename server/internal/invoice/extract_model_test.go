package invoice

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type fakeInvoiceLLM struct {
	resp *claude.Response
	err  error
	req  claude.Request
}

func (f *fakeInvoiceLLM) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	f.req = req
	return f.resp, f.err
}

func toolCallResp(id, name, args string) *claude.Response {
	return &claude.Response{Content: []claude.Block{{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage(args)}}}
}

// TestExtractWithModelParsesRussianSchemaFields guards against the exact
// bug found twice already in this project (desktop ux rounds 3/4): a
// struct with mismatched/missing json tags silently drops fields.
func TestExtractWithModelParsesRussianSchemaFields(t *testing.T) {
	args, _ := json.Marshal(map[string]any{
		"supplier": "ТОО Поставщик", "supplier_bin": "123456789012",
		"buyer": "ТОО Покупатель", "buyer_bin": "987654321098",
		"number": "1-13851", "date": "9 ноября 2026 г.",
		"items": []map[string]any{{"name": "Регенерация картриджа НР 106", "qty": 5.0, "unit": "шт", "price": 4500.0, "sum": 22500.0}},
		"total": 22500.0, "nds": 3103.45, "stavka_nds": 16.0, "summa_propisyu": "Двадцать две тысячи пятьсот тенге 00 тиын",
	})
	llm := &fakeInvoiceLLM{resp: toolCallResp("x", "extract_invoice", string(args))}
	got, err := ExtractWithModel(context.Background(), llm, "test-model", "текст счёта")
	if err != nil {
		t.Fatal(err)
	}
	want := Invoice{
		Supplier: "ТОО Поставщик", SupplierBIN: "123456789012",
		Buyer: "ТОО Покупатель", BuyerBIN: "987654321098",
		Number: "1-13851", Date: "9 ноября 2026 г.",
		Items:        []LineItem{{Name: "Регенерация картриджа НР 106", Qty: 5, Unit: "шт", Price: 4500, Sum: 22500}},
		Total:        22500,
		VAT:          3103.45,
		VATRate:      16,
		TotalInWords: "Двадцать две тысячи пятьсот тенге 00 тиын",
	}
	if got.Supplier != want.Supplier || got.SupplierBIN != want.SupplierBIN || got.Buyer != want.Buyer ||
		got.BuyerBIN != want.BuyerBIN || got.Number != want.Number || got.Date != want.Date ||
		got.Total != want.Total || got.VAT != want.VAT || got.VATRate != want.VATRate ||
		got.TotalInWords != want.TotalInWords || len(got.Items) != 1 || got.Items[0] != want.Items[0] {
		t.Fatalf("got = %+v, want %+v", got, want)
	}
}

func TestExtractWithModelErrorsWithoutToolCall(t *testing.T) {
	llm := &fakeInvoiceLLM{resp: &claude.Response{Content: []claude.Block{{Type: "text", Text: "просто текст"}}}}
	if _, err := ExtractWithModel(context.Background(), llm, "test-model", "x"); err == nil {
		t.Fatal("expected an error when the model doesn't call extract_invoice")
	}
}

func TestExtractWithModelPropagatesLLMError(t *testing.T) {
	llm := &fakeInvoiceLLM{err: context.DeadlineExceeded}
	if _, err := ExtractWithModel(context.Background(), llm, "test-model", "x"); err == nil {
		t.Fatal("expected the LLM error to propagate")
	}
}
