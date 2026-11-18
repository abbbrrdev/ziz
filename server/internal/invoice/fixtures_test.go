package invoice

import (
	"os"
	"strings"
	"testing"
)

// Задача 46, доводка п.1: golden test for ParseText (the secondary,
// regex-based cross-check — see ExtractWithModel for the primary path)
// against the real invoice fixture.
const fixturesDir = "../../../docs/tasks/46-fixtures/"

func TestParseFromPDFGoldenRealInvoice(t *testing.T) {
	pdf, err := os.ReadFile(fixturesDir + "invoice-1-13851.pdf")
	if err != nil {
		t.Fatalf("missing fixture (see docs/tasks/46-fixtures/README.md): %v", err)
	}
	inv, err := ParseFromPDF(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Total != 22500 {
		t.Errorf("Total = %v, want 22500", inv.Total)
	}
	if inv.VAT != 3103.45 {
		t.Errorf("VAT = %v, want 3103.45", inv.VAT)
	}
	if inv.VATRate != 16 {
		t.Errorf("VATRate = %v, want 16 (percent)", inv.VATRate)
	}
	if !strings.Contains(inv.Buyer, "SPM-25") {
		t.Errorf("Buyer = %q, want it to mention SPM-25", inv.Buyer)
	}
	if !strings.Contains(inv.Supplier, "Картриджная Компания") {
		t.Errorf("Supplier = %q", inv.Supplier)
	}
	if len(inv.Items) != 1 {
		t.Fatalf("Items = %#v, want exactly 1", inv.Items)
	}
	it := inv.Items[0]
	if it.Qty != 5 || it.Price != 4500 || it.Sum != 22500 {
		t.Errorf("item = %#v, want qty=5 price=4500 sum=22500", it)
	}
	if !strings.Contains(it.Name, "Регенерация картриджа НР 106") {
		t.Errorf("item name = %q", it.Name)
	}
	if errs := CheckLineArithmetic(inv.Items); len(errs) != 0 {
		t.Fatalf("real invoice's own arithmetic flagged as wrong: %v", errs)
	}
	if err := CheckTotal(inv); err != nil {
		t.Fatalf("real invoice's own total flagged as wrong: %v", err)
	}
	if err := CheckVAT(inv.Total, inv.VAT, inv.VATRate); err != nil {
		t.Fatalf("real invoice's own VAT flagged as wrong: %v", err)
	}
}

func TestParseFromPDFGoldenRealMemo(t *testing.T) {
	pdf, err := os.ReadFile(fixturesDir + "memo-example.pdf")
	if err != nil {
		t.Fatalf("missing fixture: %v", err)
	}
	// The memo template isn't an invoice — ParseFromPDF either errors (no
	// recognizable invoice fields) or, at most, doesn't crash. This test
	// exists so a future regression in PDF extraction (round 1's actual
	// bug) shows up here too, not just in internal/docread's own test.
	_, err = ParseFromPDF(pdf)
	if err == nil {
		t.Log("memo happened to parse as an invoice-shaped document — not itself a bug, just worth knowing")
	}
}
