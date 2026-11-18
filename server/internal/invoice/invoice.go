// Package invoice extracts and validates the structured data of a
// "Счёт на оплату" (Kazakhstani invoice) — задача 46 (документы по
// образцу): a report generated from an invoice must use the invoice's own
// numbers, cross-checked by arithmetic, never a model's guess.
//
// Доводка (round 2 of this task): extraction is a hybrid — ExtractWithModel
// runs one isolated model call against a strict JSON schema (handles real
// layouts: multi-line tables, label-then-value-on-the-next-line, textual
// dates), and the Check* functions below validate its answer in code
// (arithmetic, VAT, and that every number it claims actually appears
// somewhere in the source text — задача 46 доводка п.2). ParseText's
// regexes stay as a secondary, best-effort cross-check, not the primary
// path; see docs/tasks/46-fixtures/ for the real invoice/memo this was
// calibrated against.
package invoice

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/numword"
	"github.com/rauan/ziz/internal/statements"
)

// LineItem is one row of the invoice's items table.
type LineItem struct {
	Name  string
	Qty   float64
	Unit  string
	Price float64
	Sum   float64
}

// Invoice is what was extracted from a счёт на оплату — fields are empty/
// zero when the text didn't contain them. VATRate is a PERCENTAGE (16, not
// 0.16) throughout this package, matching how a real invoice states it
// ("НДС (16%)") and the model schema's own вот field.
type Invoice struct {
	Supplier     string
	SupplierBIN  string
	Buyer        string
	BuyerBIN     string
	Number       string
	Date         string
	Items        []LineItem
	Total        float64
	VAT          float64
	VATRate      float64 // percent, e.g. 16 — 0 when unknown
	TotalInWords string
}

var (
	supplierLine = regexp.MustCompile(`(?i)^поставщик[:\s]*(.*)$`)
	buyerLine    = regexp.MustCompile(`(?i)^покупатель[:\s]*(.*)$`)
	binInLine    = regexp.MustCompile(`(?i)(?:БИН\s*/?\s*ИИН|БИН|ИИН)[:\s]*(\d{9,12})`)
	numberDate   = regexp.MustCompile(`(?i)сч[её]т\s*(?:на\s*оплату)?\s*№?\s*(\S+)\s*от\s*([0-9]{1,2}[./][0-9]{1,2}[./][0-9]{2,4}|[0-9]{1,2}\s+\p{L}+\s+[0-9]{4})`)
	totalLine    = regexp.MustCompile(`(?i)^(?:итого(?: с ндс)?|всего к оплате)[:\s]*([0-9][0-9 \x{00A0}]*(?:[.,][0-9]{1,2})?)?$`)
	vatLine      = regexp.MustCompile(`(?i)(?:в\s*т\.?\s*ч\.?\s*|в том числе\s*)?ндс\s*\(?([0-9]{1,2})\s*%\)?[:\s]*([0-9][0-9 \x{00A0}]*(?:[.,][0-9]{1,2})?)?$`)
	wordsLine    = regexp.MustCompile(`(?i)сумма прописью[:\s]+(.+)`)
	// a sum-in-words line with no "Сумма прописью:" label at all — a real
	// invoice (задача 46 доводка fixture) sometimes just states it bare,
	// right after "Всего наименований …": a capitalized number word
	// ending the line in тенге/тиын.
	bareWordsLine = regexp.MustCompile(`(?i)^[А-ЯЁ][а-яёА-ЯЁ \-]+(?:тенге|тиын|теңге)\b.*$`)
	// a single-line table row: a leading item number, a name, then 2-3
	// trailing numeric columns (qty, price, sum) separated by whitespace —
	// the simple case; parseItemsMultiLine handles one row per line instead.
	itemRow = regexp.MustCompile(`^\s*\d{1,3}\s+(.+?)\s+([0-9]+(?:[.,][0-9]+)?)\s+([0-9][0-9 \x{00A0}]*(?:[.,][0-9]{1,2})?)\s+([0-9][0-9 \x{00A0}]*(?:[.,][0-9]{1,2})?)\s*$`)
)

// ParseFromPDF extracts text (internal/statements' stdlib-only extractor —
// задача 46 п.3's "PDF — текст") and parses it. ErrNoText (a scanned PDF
// with no embedded text layer) is returned as-is; задача 46 doesn't yet
// have a vision/image fallback for that case.
func ParseFromPDF(pdf []byte) (Invoice, error) {
	text, err := statements.ExtractText(pdf)
	if err != nil {
		return Invoice{}, err
	}
	return ParseText(text)
}

// ParseText extracts structured fields from PDF-extracted plain text —
// the secondary, best-effort cross-check (see ExtractWithModel for the
// primary path).
func ParseText(text string) (Invoice, error) {
	var inv Invoice
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		if line := strings.TrimSpace(raw); line != "" {
			lines = append(lines, line)
		}
	}
	// pending remembers a label seen alone on its own line ("Поставщик:"
	// with nothing after the colon) so the next non-empty line is read as
	// that field's value — the real fixture's layout, unlike this
	// package's earlier same-line-only assumption.
	pending := ""
	for i, line := range lines {
		if pending != "" {
			switch pending {
			case "supplier":
				inv.Supplier = line
			case "buyer":
				inv.Buyer = line
			case "total":
				if amt, err := parseAmount(firstAmount(line)); err == nil {
					inv.Total = amt
				}
			case "vat":
				if amt, err := parseAmount(firstAmount(line)); err == nil {
					inv.VAT = amt
				}
			}
			pending = ""
			continue
		}
		if m := supplierLine.FindStringSubmatch(line); m != nil && inv.Supplier == "" {
			if v := strings.TrimSpace(m[1]); v != "" {
				inv.Supplier = v
			} else {
				pending = "supplier"
			}
			continue
		}
		if m := buyerLine.FindStringSubmatch(line); m != nil && inv.Buyer == "" {
			if v := strings.TrimSpace(m[1]); v != "" {
				inv.Buyer = v
			} else {
				pending = "buyer"
			}
			continue
		}
		if m := numberDate.FindStringSubmatch(line); m != nil && inv.Number == "" {
			inv.Number, inv.Date = m[1], m[2]
			continue
		}
		if m := vatLine.FindStringSubmatch(line); m != nil && inv.VAT == 0 {
			if rate, err := strconv.ParseFloat(m[1], 64); err == nil {
				inv.VATRate = rate
			}
			if strings.TrimSpace(m[2]) == "" {
				pending = "vat"
			} else if amt, err := parseAmount(m[2]); err == nil {
				inv.VAT = amt
			}
			continue
		}
		if m := totalLine.FindStringSubmatch(line); m != nil && inv.Total == 0 {
			if strings.TrimSpace(m[1]) == "" {
				pending = "total"
			} else if amt, err := parseAmount(m[1]); err == nil {
				inv.Total = amt
			}
			continue
		}
		if m := wordsLine.FindStringSubmatch(line); m != nil && inv.TotalInWords == "" {
			inv.TotalInWords = strings.TrimSpace(m[1])
			continue
		}
		if inv.TotalInWords == "" && bareWordsLine.MatchString(line) {
			inv.TotalInWords = line
			continue
		}
		if bin := binInLine.FindStringSubmatch(line); bin != nil {
			switch {
			case inv.Supplier != "" && inv.SupplierBIN == "" && inv.Buyer == "":
				inv.SupplierBIN = bin[1]
			case inv.Buyer != "" && inv.BuyerBIN == "":
				inv.BuyerBIN = bin[1]
			}
		}
		if m := itemRow.FindStringSubmatch(line); m != nil {
			qty, errQ := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", "."), 64)
			price, errP := parseAmount(m[3])
			sum, errS := parseAmount(m[4])
			if errQ == nil && errP == nil && errS == nil {
				inv.Items = append(inv.Items, LineItem{Name: strings.TrimSpace(m[1]), Qty: qty, Price: price, Sum: sum})
			}
		}
		_ = i
	}
	if len(inv.Items) == 0 {
		inv.Items = parseItemsMultiLine(lines)
	}
	if inv.Supplier == "" && inv.Buyer == "" && inv.Total == 0 && len(inv.Items) == 0 {
		return inv, fmt.Errorf("не нашёл в тексте полей счёта (поставщик/покупатель/итого/позиции)")
	}
	return inv, nil
}

// firstAmount pulls the first number-looking token out of a line — used
// when a label's value landed on its own следующая line alongside other
// text (rare, but cheaper to tolerate than to assume the whole line is
// exactly the number).
func firstAmount(line string) string {
	m := regexp.MustCompile(`[0-9][0-9 \x{00A0}]*(?:[.,][0-9]{1,2})?`).FindString(line)
	return m
}

var (
	posLineRe    = regexp.MustCompile(`^\d{1,3}$`)
	qtyUnitRe    = regexp.MustCompile(`^([0-9]+(?:[.,][0-9]+)?)\s*([^\s0-9]*)$`)
	plainAmtLine = regexp.MustCompile(`^[0-9][0-9 \x{00A0}]*(?:[.,][0-9]{1,2})?$`)
)

// parseItemsMultiLine handles a real invoice's table where each cell is
// its own line — a leading bare item number, then name/qty(+unit)/price/
// sum each on the next line. It only runs when the single-line itemRow
// regex found nothing; a candidate row that doesn't fit the expected
// shape is skipped, not fatal, since this is a secondary check.
func parseItemsMultiLine(lines []string) []LineItem {
	var items []LineItem
	for i := 0; i < len(lines); i++ {
		if !posLineRe.MatchString(lines[i]) || i+4 >= len(lines) {
			continue
		}
		name := lines[i+1]
		qm := qtyUnitRe.FindStringSubmatch(lines[i+2])
		if qm == nil || !plainAmtLine.MatchString(lines[i+3]) || !plainAmtLine.MatchString(lines[i+4]) {
			continue
		}
		qty, err1 := strconv.ParseFloat(strings.ReplaceAll(qm[1], ",", "."), 64)
		price, err2 := parseAmount(lines[i+3])
		sum, err3 := parseAmount(lines[i+4])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		items = append(items, LineItem{Name: name, Qty: qty, Unit: qm[2], Price: price, Sum: sum})
		i += 4
	}
	return items
}

func parseAmount(raw string) (float64, error) {
	s := strings.NewReplacer(" ", "", " ", "", ",", ".").Replace(strings.TrimSpace(raw))
	return strconv.ParseFloat(s, 64)
}

const amountTolerance = 0.02 // rounding slack, in currency units

// CheckLineArithmetic verifies qty×price≈sum for every line (задача 46
// п.3) — returns one error per line that doesn't add up, nil if all do.
func CheckLineArithmetic(items []LineItem) []error {
	var errs []error
	for i, it := range items {
		want := it.Qty * it.Price
		if math.Abs(want-it.Sum) > amountTolerance {
			errs = append(errs, fmt.Errorf("строка %d (%q): %.2f × %.2f = %.2f, а в счёте указано %.2f",
				i+1, it.Name, it.Qty, it.Price, want, it.Sum))
		}
	}
	return errs
}

// CheckTotal verifies the line sums add up to Total.
func CheckTotal(inv Invoice) error {
	if inv.Total == 0 {
		return nil // nothing stated to check against
	}
	var sum float64
	for _, it := range inv.Items {
		sum += it.Sum
	}
	if math.Abs(sum-inv.Total) > amountTolerance {
		return fmt.Errorf("сумма позиций %.2f не совпадает с итого в счёте %.2f", sum, inv.Total)
	}
	return nil
}

// CheckVAT verifies vat == total × ratePercent / (100 + ratePercent),
// within a kopeck/tiyn — задача 46 доводка п.2. A missing rate or VAT
// figure (nothing stated to check) is not an error.
func CheckVAT(total, vat, ratePercent float64) error {
	if ratePercent <= 0 || vat == 0 || total == 0 {
		return nil
	}
	want := total * ratePercent / (100 + ratePercent)
	if math.Abs(want-vat) > amountTolerance {
		return fmt.Errorf("НДС не сходится: при ставке %.0f%% от %.2f должно быть %.2f, а в счёте указано %.2f", ratePercent, total, want, vat)
	}
	return nil
}

// CheckNumbersInText verifies every amount Invoice claims literally
// appears, in some plausible formatting, in sourceText — задача 46
// доводка п.2: guards against a model inventing a number that isn't
// actually in the document.
func CheckNumbersInText(inv Invoice, sourceText string) error {
	check := func(label string, v float64) error {
		if v == 0 || numberAppears(v, sourceText) {
			return nil
		}
		return fmt.Errorf("%s (%.2f) не встречается в тексте документа — похоже на выдумку", label, v)
	}
	if err := check("итого", inv.Total); err != nil {
		return err
	}
	if err := check("НДС", inv.VAT); err != nil {
		return err
	}
	for i, it := range inv.Items {
		if err := check(fmt.Sprintf("позиция %d, сумма", i+1), it.Sum); err != nil {
			return err
		}
	}
	return nil
}

func numberAppears(v float64, text string) bool {
	for _, variant := range amountVariants(v) {
		if strings.Contains(text, variant) {
			return true
		}
	}
	return false
}

// amountVariants renders v the handful of ways Kazakhstani/Russian
// documents commonly format a money amount — space or no thousands
// separator, comma or dot decimal, with or without kopecks/tiyn.
func amountVariants(v float64) []string {
	whole := int64(v)
	frac := int64(math.Round((v - float64(whole)) * 100))
	if frac < 0 {
		frac = -frac
	}
	grouped, plain := groupThousands(whole), strconv.FormatInt(whole, 10)
	dec := fmt.Sprintf("%02d", frac)
	return []string{grouped + "," + dec, grouped + "." + dec, plain + "," + dec, plain + "." + dec, grouped, plain}
}

func groupThousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var out []byte
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// defaultVATRatePercent is Kazakhstan's standard rate, in percent.
const defaultVATRatePercent = 12

// EnsureVAT fills VAT/VATRate from Total when the invoice text didn't
// state them — задача 46 п.3: computed in code, never guessed by a model.
// ratePercent is a percentage (16, not 0.16).
func (inv *Invoice) EnsureVAT(ratePercent float64) {
	if inv.VAT != 0 {
		return
	}
	if ratePercent <= 0 {
		ratePercent = defaultVATRatePercent
	}
	if inv.Total == 0 {
		return
	}
	vat, _ := numword.VATFromTotal(inv.Total, ratePercent/100)
	inv.VAT, inv.VATRate = vat, ratePercent
}

// EnsureTotalInWords fills TotalInWords from Total via numword when the
// invoice text didn't state one.
func (inv *Invoice) EnsureTotalInWords() {
	if inv.TotalInWords != "" || inv.Total == 0 {
		return
	}
	inv.TotalInWords = numword.AmountInWords(inv.Total)
}

// legalForm strips common Kazakhstani legal-entity prefixes/suffixes
// (ТОО, ИП, АО, ...) and normalizes case/quotes/whitespace, so
// BuyerMatchesOrganization compares names, not formatting.
var legalForm = regexp.MustCompile(`(?i)^\s*(тоо|ип|ао|тду|пк|гу)\s+|["«»'“”]`)

// BuyerMatchesOrganization reports whether an invoice's buyer name
// plausibly names orgName — задача 46 п.4: if it doesn't, the person must
// be asked, not have a document silently generated for the wrong company.
func BuyerMatchesOrganization(buyer, orgName string) bool {
	norm := func(s string) string {
		s = legalForm.ReplaceAllString(s, "")
		return strings.ToLower(strings.Join(strings.Fields(s), " "))
	}
	b, o := norm(buyer), norm(orgName)
	if b == "" || o == "" {
		return false
	}
	return b == o || strings.Contains(b, o) || strings.Contains(o, b)
}
