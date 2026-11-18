package numword

import "testing"

func TestWords(t *testing.T) {
	for _, tt := range []struct {
		n    int64
		want string
	}{
		{0, "ноль"},
		{1, "один"},
		{2, "два"},
		{11, "одиннадцать"},
		{15, "пятнадцать"},
		{21, "двадцать один"},
		{100, "сто"},
		{101, "сто один"},
		{999, "девятьсот девяносто девять"},
		{1000, "одна тысяча"},
		{2000, "две тысячи"},
		{5000, "пять тысяч"},
		{11000, "одиннадцать тысяч"},
		{21000, "двадцать одна тысяча"},
		{22500, "двадцать две тысячи пятьсот"}, // задача 46 п.7's exact example
		{100000, "сто тысяч"},
		{1000000, "один миллион"},
		{2000000, "два миллиона"},
		{5000000, "пять миллионов"},
		{1234567, "один миллион двести тридцать четыре тысячи пятьсот шестьдесят семь"},
		{-5, "минус пять"},
	} {
		if got := Words(tt.n); got != tt.want {
			t.Errorf("Words(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestAmountInWords(t *testing.T) {
	for _, tt := range []struct {
		amount float64
		want   string
	}{
		{22500, "Двадцать две тысячи пятьсот тенге 00 тиын"},
		{22500.5, "Двадцать две тысячи пятьсот тенге 50 тиын"},
		{1, "Один тенге 00 тиын"},
		{0, "Ноль тенге 00 тиын"},
	} {
		if got := AmountInWords(tt.amount); got != tt.want {
			t.Errorf("AmountInWords(%v) = %q, want %q", tt.amount, got, tt.want)
		}
	}
}

// TestVATFromTotal16Percent is задача 46 п.7's exact test: НДС 16% из
// суммы с НДС.
func TestVATFromTotal16Percent(t *testing.T) {
	vat, net := VATFromTotal(116, 0.16)
	if vat != 16 || net != 100 {
		t.Fatalf("VATFromTotal(116, 0.16) = vat=%v net=%v, want vat=16 net=100", vat, net)
	}
	// a less round figure, rounded to the nearest tiyn/kopeck.
	vat2, net2 := VATFromTotal(22500, 0.16)
	if got := vat2 + net2; got != 22500 {
		t.Fatalf("vat+net = %v, want the original total back (22500)", got)
	}
	if vat2 <= 0 || net2 <= 0 {
		t.Fatalf("vat=%v net=%v, both must be positive", vat2, net2)
	}
}
