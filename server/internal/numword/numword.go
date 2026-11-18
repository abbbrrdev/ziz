// Package numword spells out numbers and money amounts in Russian words —
// задача 46 (документы по образцу): an invoice's "сумма прописью" and НДС
// must come from the invoice itself when it states them, and be computed
// in code otherwise — never guessed by a model. Stdlib only.
package numword

import (
	"fmt"
	"math"
	"strings"
)

var onesMasculine = [...]string{"", "один", "два", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}
var onesFeminine = [...]string{"", "одна", "две", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}
var teens = [...]string{"десять", "одиннадцать", "двенадцать", "тринадцать", "четырнадцать", "пятнадцать", "шестнадцать", "семнадцать", "восемнадцать", "девятнадцать"}
var tens = [...]string{"", "", "двадцать", "тридцать", "сорок", "пятьдесят", "шестьдесят", "семьдесят", "восемьдесят", "девяносто"}
var hundreds = [...]string{"", "сто", "двести", "триста", "четыреста", "пятьсот", "шестьсот", "семьсот", "восемьсот", "девятьсот"}

// scale is one group-of-3-digits' name, in its one/few/many agreement
// forms ("тысяча"/"тысячи"/"тысяч") — feminine controls whether 1/2 in
// that group read "одна"/"две" (thousands) or "один"/"два" (everything else).
type scale struct {
	one, few, many string
	feminine       bool
}

var scales = []scale{
	{}, // units: no scale word
	{"тысяча", "тысячи", "тысяч", true},         // thousands (feminine)
	{"миллион", "миллиона", "миллионов", false}, // millions
	{"миллиард", "миллиарда", "миллиардов", false},
	{"триллион", "триллиона", "триллионов", false},
}

// Words spells out a non-negative (or negative) integer in Russian, e.g.
// 22500 → "двадцать две тысячи пятьсот".
func Words(n int64) string {
	if n == 0 {
		return "ноль"
	}
	if n < 0 {
		return "минус " + Words(-n)
	}
	var groups []int
	for x := n; x > 0; x /= 1000 {
		groups = append(groups, int(x%1000))
	}
	var parts []string
	for i := len(groups) - 1; i >= 0; i-- {
		g := groups[i]
		if g == 0 {
			continue
		}
		var sc scale
		if i < len(scales) {
			sc = scales[i]
		}
		parts = append(parts, triplet(g, sc.feminine)...)
		if i > 0 {
			parts = append(parts, pluralForm(g, sc))
		}
	}
	return strings.Join(parts, " ")
}

// triplet spells out 0-999.
func triplet(n int, feminine bool) []string {
	var words []string
	if h := n / 100; h > 0 {
		words = append(words, hundreds[h])
	}
	r := n % 100
	switch {
	case r >= 10 && r < 20:
		words = append(words, teens[r-10])
	default:
		if t := r / 10; t > 0 {
			words = append(words, tens[t])
		}
		if o := r % 10; o > 0 {
			if feminine {
				words = append(words, onesFeminine[o])
			} else {
				words = append(words, onesMasculine[o])
			}
		}
	}
	return words
}

// pluralForm picks one/few/many Russian numeral agreement — 11-14 always
// take "many" (пятнадцать тысяч, not тысячи) even though their last digit
// alone would otherwise suggest "few".
func pluralForm(n int, s scale) string {
	n %= 100
	if n >= 11 && n <= 14 {
		return s.many
	}
	switch n % 10 {
	case 1:
		return s.one
	case 2, 3, 4:
		return s.few
	default:
		return s.many
	}
}

// AmountInWords spells out a money amount Kazakhstan-style: the integer
// part in words plus "тенге" (an invariant loanword in Russian — it never
// declines), the fractional part as two digits of "тиын" ("22 500
// (Двадцать две тысячи пятьсот) тенге 00 тиын"). amount is rounded to the
// nearest tiyn first — float money math is never exact.
func AmountInWords(amount float64) string {
	cents := int64(math.Round(amount * 100))
	whole, frac := cents/100, cents%100
	words := capitalize(Words(whole))
	return fmt.Sprintf("%s тенге %02d тиын", words, frac)
}

// VATFromTotal splits a VAT-inclusive total into its VAT amount and the
// amount net of VAT, at the given rate (0.16 for 16%) — задача 46: an
// invoice's VAT is read from the invoice when it states it; this is the
// code fallback when it doesn't, never a model's guess.
func VATFromTotal(totalWithVAT, rate float64) (vat, netOfVAT float64) {
	netOfVAT = totalWithVAT / (1 + rate)
	vat = totalWithVAT - netOfVAT
	return round2(vat), round2(netOfVAT)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	return string(r)
}
