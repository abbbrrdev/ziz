// Package statements extracts recurring charges from a bank-statement PDF.
// It deliberately keeps the PDF and individual transactions in memory only.
package statements

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Transaction is one debit from a statement. Amount is always positive.
type Transaction struct {
	Date     time.Time
	Merchant string
	Amount   float64
	Currency string
}

// Subscription is a recurring charge inferred from at least two debits.
// It intentionally contains no account, card or statement identifiers.
type Subscription struct {
	Name          string    `json:"name"`
	Amount        float64   `json:"amount"`
	Currency      string    `json:"currency"`
	Frequency     string    `json:"frequency"`
	Category      string    `json:"category"`
	LastCharge    time.Time `json:"last_charge"`
	NextCharge    time.Time `json:"next_charge"`
	MonthlyAmount float64   `json:"monthly_amount"`
	CanCancel     bool      `json:"can_cancel"`
	CancelHint    string    `json:"cancel_hint,omitempty"`
}

// CategoryTotal is one monthly subtotal in an Analysis.
type CategoryTotal struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

// Analysis contains only the useful summary. The source PDF and transactions
// are deliberately not retained after this value is returned to the app.
type Analysis struct {
	Transactions  int             `json:"transactions"`
	Subscriptions []Subscription  `json:"subscriptions"`
	Categories    []CategoryTotal `json:"categories"`
	MonthlyTotal  float64         `json:"monthly_total"`
}

// Analyze finds charges with one payee, a similar amount and a roughly weekly,
// monthly or yearly cadence. Two matching charges are enough to surface a
// candidate; the wording stays deliberately tentative in Format.
func Analyze(in []Transaction, now time.Time) Analysis {
	byMerchant := make(map[string][]Transaction)
	for _, tx := range in {
		tx.Merchant = cleanMerchant(tx.Merchant)
		if tx.Date.IsZero() || tx.Merchant == "" || tx.Amount <= 0 {
			continue
		}
		byMerchant[merchantKey(tx.Merchant)] = append(byMerchant[merchantKey(tx.Merchant)], tx)
	}

	out := Analysis{Transactions: len(in)}
	for _, txs := range byMerchant {
		cluster, frequency := recurringCluster(txs)
		if len(cluster) < 2 || frequency == "" {
			continue
		}
		slices.SortFunc(cluster, func(a, b Transaction) int { return a.Date.Compare(b.Date) })
		amount := medianAmounts(cluster)
		name := preferredMerchant(cluster)
		category, canCancel, hint := subscriptionDetails(name)
		last := cluster[len(cluster)-1].Date
		next := nextCharge(last, frequency, now)
		monthly := monthlyAmount(amount, frequency)
		out.Subscriptions = append(out.Subscriptions, Subscription{
			Name: name, Amount: amount, Currency: currency(cluster), Frequency: frequency,
			Category: category, LastCharge: last, NextCharge: next, MonthlyAmount: monthly,
			CanCancel: canCancel, CancelHint: hint,
		})
	}
	sort.Slice(out.Subscriptions, func(i, j int) bool {
		if out.Subscriptions[i].MonthlyAmount == out.Subscriptions[j].MonthlyAmount {
			return out.Subscriptions[i].Name < out.Subscriptions[j].Name
		}
		return out.Subscriptions[i].MonthlyAmount > out.Subscriptions[j].MonthlyAmount
	})
	categoryTotals := make(map[string]float64)
	for _, sub := range out.Subscriptions {
		out.MonthlyTotal += sub.MonthlyAmount
		categoryTotals[sub.Category] += sub.MonthlyAmount
	}
	for name, amount := range categoryTotals {
		out.Categories = append(out.Categories, CategoryTotal{Name: name, Amount: amount})
	}
	sort.Slice(out.Categories, func(i, j int) bool { return out.Categories[i].Name < out.Categories[j].Name })
	return out
}

func recurringCluster(txs []Transaction) ([]Transaction, string) {
	if len(txs) < 2 {
		return nil, ""
	}
	txs = slices.Clone(txs)
	slices.SortFunc(txs, func(a, b Transaction) int { return a.Date.Compare(b.Date) })
	var best []Transaction
	for _, seed := range txs {
		var cluster []Transaction
		for _, candidate := range txs {
			if similarAmount(seed.Amount, candidate.Amount) {
				cluster = append(cluster, candidate)
			}
		}
		if len(cluster) > len(best) {
			best = cluster
		}
	}
	if len(best) < 2 {
		return nil, ""
	}
	frequencies := map[string]int{}
	for i := 1; i < len(best); i++ {
		days := int(math.Round(best[i].Date.Sub(best[i-1].Date).Hours() / 24))
		switch {
		case days >= 5 && days <= 10:
			frequencies["weekly"]++
		case days >= 20 && days <= 40:
			frequencies["monthly"]++
		case days >= 330 && days <= 400:
			frequencies["yearly"]++
		}
	}
	frequency, count := "", 0
	for _, candidate := range []string{"monthly", "weekly", "yearly"} {
		if frequencies[candidate] > count {
			frequency, count = candidate, frequencies[candidate]
		}
	}
	if count == 0 {
		return nil, ""
	}
	return best, frequency
}

func similarAmount(a, b float64) bool {
	if a == 0 || b == 0 {
		return false
	}
	return math.Abs(a-b)/math.Max(a, b) <= .12
}

func medianAmounts(txs []Transaction) float64 {
	amounts := make([]float64, len(txs))
	for i, tx := range txs {
		amounts[i] = tx.Amount
	}
	sort.Float64s(amounts)
	return amounts[len(amounts)/2]
}

func currency(txs []Transaction) string {
	for _, tx := range txs {
		if tx.Currency != "" {
			return tx.Currency
		}
	}
	return "KZT"
}

func preferredMerchant(txs []Transaction) string {
	counts := make(map[string]int)
	for _, tx := range txs {
		counts[cleanMerchant(tx.Merchant)]++
	}
	name, n := "", 0
	for candidate, count := range counts {
		if count > n || (count == n && candidate < name) {
			name, n = candidate, count
		}
	}
	return MaskSensitive(name)
}

func nextCharge(last time.Time, frequency string, now time.Time) time.Time {
	next := last
	add := func(t time.Time) time.Time {
		switch frequency {
		case "weekly":
			return t.AddDate(0, 0, 7)
		case "yearly":
			return t.AddDate(1, 0, 0)
		default:
			return t.AddDate(0, 1, 0)
		}
	}
	for !next.After(now) {
		next = add(next)
	}
	return next
}

func monthlyAmount(amount float64, frequency string) float64 {
	switch frequency {
	case "weekly":
		return amount * 52 / 12
	case "yearly":
		return amount / 12
	default:
		return amount
	}
}

func subscriptionDetails(name string) (category string, canCancel bool, hint string) {
	lower := strings.ToLower(name)
	switch {
	case containsAny(lower, "netflix", "spotify", "youtube", "ivi", "kinopoisk", "disney", "okko"):
		return "Развлечения", true, "в аккаунте сервиса открой раздел «Подписка» или «Платежи» и выбери отмену"
	case containsAny(lower, "apple.com", "itunes", "icloud"):
		return "Облако", true, "на iPhone: Настройки → твоё имя → Подписки; на Android — в приложении Apple Music/TV"
	case containsAny(lower, "google one", "google play", "google storage", "drive.google"):
		return "Облако", true, "в Google Play: профиль → Платежи и подписки → Подписки"
	case containsAny(lower, "dropbox", "onedrive"):
		return "Облако", true, "в аккаунте сервиса в разделе Billing / «Подписка»"
	case containsAny(lower, "adobe", "microsoft", "chatgpt", "openai", "canva", "notion", "figma"):
		return "Сервисы", true, "в аккаунте сервиса открой Billing / «Подписка» и отключи продление"
	case containsAny(lower, "kcell", "activ", "tele2", "beeline", "altel"):
		return "Связь", false, ""
	case containsAny(lower, "electric", "water", "газ", "коммун", "тепло"):
		return "Коммунальные", false, ""
	case containsAny(lower, "kaspi", "halyk", "credit", "loan", "кредит", "заём"):
		return "Финансы", false, ""
	case containsAny(lower, "fitness", "gym", "world class", "fit"):
		return "Здоровье", true, "в приложении или на сайте клуба: раздел «Абонемент» / «Подписка»"
	default:
		return "Другое", true, "проверь в приложении или на сайте получателя раздел «Подписка» или «Регулярные платежи»"
	}
}

func containsAny(s string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(s, value) {
			return true
		}
	}
	return false
}

func cleanMerchant(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, " -–—|;,:.\t")
	return MaskSensitive(s)
}

func merchantKey(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer(".com", "", ".kz", "", " ltd", "", " llc", "", " ип ", " ").Replace(s)
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'а' && r <= 'я') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, s)
}

var sensitiveNumber = regexp.MustCompile(`(?:\d[ -]?){11,18}\d`)

// MaskSensitive removes card and account number-shaped sequences before they
// can reach a reply or the consent-only summary store.
func MaskSensitive(s string) string {
	return sensitiveNumber.ReplaceAllStringFunc(s, func(found string) string {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, found)
		if len(digits) < 12 {
			return found
		}
		return "**** " + digits[len(digits)-4:]
	})
}

// Format turns an Analysis into the direct, deterministic private reply. It
// never uses an LLM, so statement text cannot end up in model context.
func Format(analysis Analysis) string {
	if len(analysis.Subscriptions) == 0 {
		return "Повторяющихся списаний не нашёл. Выписку не сохраняю."
	}
	var b strings.Builder
	b.WriteString("Нашёл регулярные списания:\n")
	for _, sub := range analysis.Subscriptions {
		fmt.Fprintf(&b, "- %s — %s, %s; следующее примерно %s.\n", MaskSensitive(sub.Name), money(sub.Amount, sub.Currency), frequencyText(sub.Frequency), sub.NextCharge.Format("02.01"))
	}
	fmt.Fprintf(&b, "Итого: примерно %s в месяц.\n", money(analysis.MonthlyTotal, "KZT"))
	if len(analysis.Categories) > 0 {
		b.WriteString("По категориям: ")
		for i, total := range analysis.Categories {
			if i > 0 {
				b.WriteString("; ")
			}
			fmt.Fprintf(&b, "%s — %s", total.Name, money(total.Amount, "KZT"))
		}
		b.WriteString(".\n")
	}
	first := true
	for _, sub := range analysis.Subscriptions {
		if !sub.CanCancel {
			continue
		}
		if first {
			b.WriteString("Что можно отменить, если уже не нужно:\n")
			first = false
		}
		fmt.Fprintf(&b, "- %s — %s.\n", MaskSensitive(sub.Name), sub.CancelHint)
	}
	b.WriteString("Саму выписку и операции не храню. Если хочешь оставить только этот список, напиши «запомни подписки».")
	return b.String()
}

func frequencyText(frequency string) string {
	switch frequency {
	case "weekly":
		return "раз в неделю"
	case "yearly":
		return "раз в год"
	default:
		return "раз в месяц"
	}
}

func money(amount float64, currency string) string {
	n := int64(math.Round(amount))
	if n < 0 {
		n = -n
	}
	digits := fmt.Sprintf("%d", n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + " " + digits[i:]
	}
	if currency == "" || strings.EqualFold(currency, "KZT") || currency == "₸" {
		return digits + " ₸"
	}
	return digits + " " + currency
}
