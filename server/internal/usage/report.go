package usage

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type Cost struct {
	Name string
	USD  float64
}

type Count struct {
	Name  string
	Value int
}

type UserCost struct {
	Hash string
	USD  float64
}

type Report struct {
	From, To                time.Time
	TotalUSD                float64
	Events, ActiveUserDays  int
	CostPerActiveUserDayUSD float64
	ByFeature, ByProvider   []Cost
	TopUsers                []UserCost
	NewUsers                int
	NewUsersBySource        []Count
}

// Summary reads JSONL events and aggregates inclusive local calendar days.
func (r *Recorder) Summary(days int, at time.Time) (Report, error) {
	if days < 1 {
		days = 1
	}
	if at.IsZero() {
		at = r.now()
	}
	to := time.Date(at.In(r.loc).Year(), at.In(r.loc).Month(), at.In(r.loc).Day(), 23, 59, 59, 999999999, r.loc)
	from := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, r.loc).AddDate(0, 0, 1-days)
	r.mu.Lock()
	defer r.mu.Unlock()
	var events []Event
	for month := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, r.loc); !month.After(to); month = month.AddDate(0, 1, 0) {
		items, err := r.eventsInMonth(month)
		if err != nil {
			return Report{}, err
		}
		events = append(events, items...)
	}
	feature, provider, users := map[string]float64{}, map[string]float64{}, map[string]map[string]bool{}
	newUsersBySource := map[string]int{}
	report := Report{From: from, To: to}
	for _, event := range events {
		local := event.At.In(r.loc)
		if local.Before(from) || local.After(to) {
			continue
		}
		report.Events++
		report.TotalUSD += event.CostUSD
		feature[event.Feature] += event.CostUSD
		provider[event.Provider] += event.CostUSD
		if event.Feature == FeatureNewUser && event.NewUserSource != "" {
			report.NewUsers++
			newUsersBySource[event.NewUserSource]++
		}
		if event.UserHash != "" {
			day := local.Format(time.DateOnly)
			if users[day] == nil {
				users[day] = map[string]bool{}
			}
			users[day][event.UserHash] = true
		}
	}
	userCost := map[string]float64{}
	for _, event := range events {
		local := event.At.In(r.loc)
		if !local.Before(from) && !local.After(to) && event.UserHash != "" {
			userCost[event.UserHash] += event.CostUSD
		}
	}
	for _, set := range users {
		report.ActiveUserDays += len(set)
	}
	if report.ActiveUserDays > 0 {
		report.CostPerActiveUserDayUSD = report.TotalUSD / float64(report.ActiveUserDays)
	}
	report.ByFeature, report.ByProvider = costs(feature), costs(provider)
	report.NewUsersBySource = counts(newUsersBySource)
	for hash, usd := range userCost {
		report.TopUsers = append(report.TopUsers, UserCost{Hash: hash, USD: usd})
	}
	sort.Slice(report.TopUsers, func(i, j int) bool { return report.TopUsers[i].USD > report.TopUsers[j].USD })
	if len(report.TopUsers) > 10 {
		report.TopUsers = report.TopUsers[:10]
	}
	return report, nil
}

func counts(values map[string]int) []Count {
	out := make([]Count, 0, len(values))
	for name, value := range values {
		out = append(out, Count{Name: name, Value: value})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Value == out[j].Value {
			return out[i].Name < out[j].Name
		}
		return out[i].Value > out[j].Value
	})
	return out
}

func costs(values map[string]float64) []Cost {
	out := make([]Cost, 0, len(values))
	for name, usd := range values {
		out = append(out, Cost{Name: name, USD: usd})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].USD > out[j].USD })
	return out
}

func (r Report) String() string {
	days := int(r.To.Sub(r.From).Hours()/24) + 1
	var b strings.Builder
	fmt.Fprintf(&b, "Расходы за %d дн. (%s–%s): $%.4f\n", days, r.From.Format("02.01"), r.To.Format("02.01"), r.TotalUSD)
	fmt.Fprintf(&b, "Событий: %d; на активного пользователя в день: $%.4f\n", r.Events, r.CostPerActiveUserDayUSD)
	writeNewUsers(&b, r)
	writeCosts(&b, "Функции", r.ByFeature)
	writeCosts(&b, "Провайдеры", r.ByProvider)
	if len(r.TopUsers) > 0 {
		b.WriteString("Топ пользователей:\n")
		for _, user := range r.TopUsers {
			fmt.Fprintf(&b, "- %s — $%.4f\n", user.Hash, user.USD)
		}
	}
	return strings.TrimSpace(b.String())
}

func (r Report) ShortString() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Расходы: $%.4f; событий: %d; на активного пользователя/день: $%.4f", r.TotalUSD, r.Events, r.CostPerActiveUserDayUSD)
	if r.NewUsers > 0 {
		fmt.Fprintf(&b, "; новых пользователей: %d", r.NewUsers)
	}
	if len(r.ByFeature) > 0 {
		b.WriteString("\nФункции: ")
		for i, item := range r.ByFeature {
			if i == 3 {
				break
			}
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s $%.4f", item.Name, item.USD)
		}
	}
	return b.String()
}

func writeNewUsers(b *strings.Builder, r Report) {
	if r.NewUsers == 0 {
		return
	}
	fmt.Fprintf(b, "Новые пользователи: %d", r.NewUsers)
	if len(r.NewUsersBySource) > 0 {
		parts := make([]string, 0, len(r.NewUsersBySource))
		for _, item := range r.NewUsersBySource {
			parts = append(parts, fmt.Sprintf("%s %d", item.Name, item.Value))
		}
		fmt.Fprintf(b, " (%s)", strings.Join(parts, ", "))
	}
	b.WriteByte('\n')
}

func writeCosts(b *strings.Builder, title string, items []Cost) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", title)
	for _, item := range items {
		fmt.Fprintf(b, "- %s — $%.4f\n", item.Name, item.USD)
	}
}
