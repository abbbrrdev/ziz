package invoice

import (
	"strings"
	"testing"
)

const sampleInvoiceText = `Счёт на оплату № 145 от 12.11.2026
Поставщик: ТОО "Альфа Снаб"
Покупатель: ТОО "Бета Трейд"

1 Заправка картриджа для принтера 5 4500.00 22500.00

Итого: 22500.00
Сумма прописью: Двадцать две тысячи пятьсот тенге 00 тиын`

func TestParseTextExtractsHeaderAndItems(t *testing.T) {
	inv, err := ParseText(sampleInvoiceText)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Supplier != `ТОО "Альфа Снаб"` {
		t.Errorf("Supplier = %q", inv.Supplier)
	}
	if inv.Buyer != `ТОО "Бета Трейд"` {
		t.Errorf("Buyer = %q", inv.Buyer)
	}
	if inv.Number != "145" || inv.Date != "12.11.2026" {
		t.Errorf("Number/Date = %q/%q", inv.Number, inv.Date)
	}
	if inv.Total != 22500 {
		t.Errorf("Total = %v, want 22500", inv.Total)
	}
	if inv.TotalInWords != "Двадцать две тысячи пятьсот тенге 00 тиын" {
		t.Errorf("TotalInWords = %q", inv.TotalInWords)
	}
	if len(inv.Items) != 1 {
		t.Fatalf("Items = %#v, want exactly 1", inv.Items)
	}
	it := inv.Items[0]
	if it.Qty != 5 || it.Price != 4500 || it.Sum != 22500 {
		t.Errorf("item = %#v", it)
	}
	if !strings.Contains(it.Name, "картридж") {
		t.Errorf("item name = %q", it.Name)
	}
}

func TestParseTextErrorsOnUnrecognizedText(t *testing.T) {
	if _, err := ParseText("просто какой-то текст без полей счёта"); err == nil {
		t.Fatal("expected an error for text with no recognizable invoice fields")
	}
}

func TestCheckLineArithmeticCatchesWrongLineSum(t *testing.T) {
	items := []LineItem{{Name: "картридж", Qty: 5, Price: 4500, Sum: 22500}}
	if errs := CheckLineArithmetic(items); len(errs) != 0 {
		t.Fatalf("correct line flagged as wrong: %v", errs)
	}
	items[0].Sum = 20000 // wrong on purpose
	errs := CheckLineArithmetic(items)
	if len(errs) != 1 {
		t.Fatalf("errs = %v, want exactly 1", errs)
	}
}

func TestCheckTotalCatchesMismatch(t *testing.T) {
	inv := Invoice{Items: []LineItem{{Sum: 22500}}, Total: 22500}
	if err := CheckTotal(inv); err != nil {
		t.Fatalf("correct total flagged as wrong: %v", err)
	}
	inv.Total = 20000
	if err := CheckTotal(inv); err == nil {
		t.Fatal("expected a mismatch error")
	}
}

// TestEnsureVAT16Percent is задача 46 п.7's exact case: НДС 16% из суммы с
// НДС, computed in code when the invoice itself didn't state it.
func TestEnsureVAT16Percent(t *testing.T) {
	inv := Invoice{Total: 116}
	inv.EnsureVAT(16) // percent, not a fraction — this package's convention
	if inv.VAT != 16 {
		t.Fatalf("VAT = %v, want 16", inv.VAT)
	}
	if inv.VATRate != 16 {
		t.Fatalf("VATRate = %v, want 16", inv.VATRate)
	}

	// an invoice that already states its own VAT must not be overwritten.
	stated := Invoice{Total: 116, VAT: 12.34}
	stated.EnsureVAT(16)
	if stated.VAT != 12.34 {
		t.Fatalf("stated VAT overwritten: %v", stated.VAT)
	}
}

// TestCheckVAT16Percent is задача 46 доводка п.2's exact formula: НДС =
// итого × ставка / (100 + ставка).
func TestCheckVAT16Percent(t *testing.T) {
	if err := CheckVAT(116, 16, 16); err != nil {
		t.Fatalf("correct VAT flagged as wrong: %v", err)
	}
	if err := CheckVAT(22500, 3103.45, 16); err != nil {
		t.Fatalf("real fixture's VAT flagged as wrong: %v", err)
	}
	if err := CheckVAT(116, 20, 16); err == nil {
		t.Fatal("expected a VAT mismatch error")
	}
	if err := CheckVAT(116, 0, 16); err != nil {
		t.Fatalf("no VAT stated must not error: %v", err)
	}
}

func TestCheckNumbersInTextCatchesInventedAmount(t *testing.T) {
	text := "Итого: 22 500,00\nНДС: 3 103,45"
	inv := Invoice{Total: 22500, VAT: 3103.45, Items: []LineItem{{Sum: 22500}}}
	if err := CheckNumbersInText(inv, text); err != nil {
		t.Fatalf("real numbers flagged as missing: %v", err)
	}
	inv.Total = 99999
	if err := CheckNumbersInText(inv, text); err == nil {
		t.Fatal("expected an error for a total that isn't in the text at all")
	}
}

func TestEnsureTotalInWords(t *testing.T) {
	inv := Invoice{Total: 22500}
	inv.EnsureTotalInWords()
	if inv.TotalInWords != "Двадцать две тысячи пятьсот тенге 00 тиын" {
		t.Fatalf("TotalInWords = %q", inv.TotalInWords)
	}
	stated := Invoice{Total: 22500, TotalInWords: "уже было"}
	stated.EnsureTotalInWords()
	if stated.TotalInWords != "уже было" {
		t.Fatal("stated TotalInWords overwritten")
	}
}

// TestBuyerMatchesOrganization is задача 46 п.7's buyer-mismatch check.
func TestBuyerMatchesOrganization(t *testing.T) {
	for _, tt := range []struct {
		buyer, org string
		want       bool
	}{
		{`ТОО "Бета Трейд"`, "Бета Трейд", true},
		{`ТОО "Бета Трейд"`, `ИП Бета Трейд`, true},
		{`ТОО "Альфа Снаб"`, "Бета Трейд", false},
		{"", "Бета Трейд", false},
	} {
		if got := BuyerMatchesOrganization(tt.buyer, tt.org); got != tt.want {
			t.Errorf("BuyerMatchesOrganization(%q, %q) = %v, want %v", tt.buyer, tt.org, got, tt.want)
		}
	}
}
