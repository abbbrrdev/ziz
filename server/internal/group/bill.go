package group

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Bill is a deliberately small, opt-in record produced only after someone
// selects an action for a receipt. Unlike ordinary group messages, item names
// and claims are needed to calculate the requested split.
type Bill struct {
	ID      string     `json:"id"`
	GroupID string     `json:"group_id"`
	Mode    string     `json:"mode"` // equal | items
	Total   float64    `json:"total"`
	Items   []BillItem `json:"items,omitempty"`
	People  int        `json:"people,omitempty"`
	Closed  bool       `json:"closed,omitempty"`
	Created time.Time  `json:"created"`
}

type BillItem struct {
	Name     string            `json:"name"`
	Price    float64           `json:"price"`
	Claimers map[string]string `json:"claimers,omitempty"` // id → display name
}

type BillShare struct {
	Name  string
	Total float64
}

type BillResult struct {
	Total, Unclaimed float64
	People           int
	Shares           []BillShare
}

func (s *Store) CreateBill(groupID, mode string, total float64, items []BillItem, now time.Time) (Bill, error) {
	if strings.TrimSpace(groupID) == "" || (mode != "equal" && mode != "items") || total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return Bill{}, errors.New("некорректный счёт")
	}
	if mode == "items" {
		if len(items) == 0 || len(items) > 20 {
			return Bill{}, errors.New("для разбора нужны позиции чека")
		}
		for i := range items {
			items[i].Name = strings.TrimSpace(items[i].Name)
			if items[i].Name == "" || items[i].Price < 0 || math.IsNaN(items[i].Price) || math.IsInf(items[i].Price, 0) {
				return Bill{}, errors.New("некорректная позиция чека")
			}
			items[i].Claimers = nil
		}
	}
	b := Bill{ID: newID(), GroupID: groupID, Mode: mode, Total: total, Items: items, Created: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disk.Bills = append(s.disk.Bills, b)
	return cloneBill(b), s.saveLocked()
}

func (s *Store) ActiveBill(groupID string) (Bill, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Bills) - 1; i >= 0; i-- {
		b := s.disk.Bills[i]
		if b.GroupID == groupID && !b.Closed {
			return cloneBill(b), true
		}
	}
	return Bill{}, false
}

func (s *Store) SetBillPeople(id string, people int) (Bill, error) {
	if people < 2 || people > 100 {
		return Bill{}, errors.New("нужно от 2 до 100 человек")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Bills {
		b := &s.disk.Bills[i]
		if b.ID == id {
			if b.Closed || b.Mode != "equal" {
				return Bill{}, errors.New("этот счёт нельзя делить поровну")
			}
			b.People = people
			if err := s.saveLocked(); err != nil {
				return Bill{}, err
			}
			return cloneBill(*b), nil
		}
	}
	return Bill{}, errors.New("счёт не найден")
}

// ClaimBill replaces a participant's previous positions. The submitted name
// is stored only inside this explicitly chosen receipt split.
func (s *Store) ClaimBill(id, author, name string, indices []int) (Bill, error) {
	if author == "" || len(indices) == 0 {
		return Bill{}, errors.New("непонятно, кто и что выбрал")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Bills {
		b := &s.disk.Bills[i]
		if b.ID != id {
			continue
		}
		if b.Closed || b.Mode != "items" {
			return Bill{}, errors.New("позиции этого счёта уже закрыты")
		}
		seen := make(map[int]bool, len(indices))
		for _, n := range indices {
			if n < 0 || n >= len(b.Items) || seen[n] {
				return Bill{}, errors.New("такой позиции нет")
			}
			seen[n] = true
		}
		for j := range b.Items {
			delete(b.Items[j].Claimers, author)
		}
		for _, n := range indices {
			if b.Items[n].Claimers == nil {
				b.Items[n].Claimers = map[string]string{}
			}
			b.Items[n].Claimers[author] = strings.TrimSpace(name)
		}
		if err := s.saveLocked(); err != nil {
			return Bill{}, err
		}
		return cloneBill(*b), nil
	}
	return Bill{}, errors.New("счёт не найден")
}

func (s *Store) CloseBill(id string) (BillResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Bills {
		b := &s.disk.Bills[i]
		if b.ID != id {
			continue
		}
		result := billResult(*b)
		b.Closed = true
		if err := s.saveLocked(); err != nil {
			return BillResult{}, err
		}
		return result, nil
	}
	return BillResult{}, errors.New("счёт не найден")
}

func billResult(b Bill) BillResult {
	r := BillResult{Total: b.Total}
	if b.Mode == "equal" {
		r.People = b.People
		return r
	}
	shares := map[string]float64{}
	names := map[string]string{}
	for _, item := range b.Items {
		if len(item.Claimers) == 0 {
			r.Unclaimed += item.Price
			continue
		}
		for id, name := range item.Claimers {
			shares[id] += item.Price / float64(len(item.Claimers))
			names[id] = name
		}
	}
	for id, total := range shares {
		name := names[id]
		if name == "" {
			name = "участник"
		}
		r.Shares = append(r.Shares, BillShare{Name: name, Total: roundMoney(total)})
	}
	slices.SortFunc(r.Shares, func(a, b BillShare) int { return strings.Compare(a.Name, b.Name) })
	r.People = len(r.Shares)
	r.Unclaimed = roundMoney(r.Unclaimed)
	return r
}

func cloneBill(b Bill) Bill {
	b.Items = slices.Clone(b.Items)
	for i := range b.Items {
		if b.Items[i].Claimers != nil {
			b.Items[i].Claimers = make(map[string]string, len(b.Items[i].Claimers))
			for id, name := range b.Items[i].Claimers {
				b.Items[i].Claimers[id] = name
			}
		}
	}
	return b
}

func roundMoney(v float64) float64 { return math.Round(v*100) / 100 }

// ParseBillClaim accepts only "я 1,3" (optionally addressed to Ziz), so
// ordinary group talk cannot accidentally change a selected receipt.
func ParseBillClaim(text string, count int) ([]int, bool) {
	text = strings.TrimSpace(stripZizPrefix(strings.ToLower(text)))
	if !strings.HasPrefix(text, "я ") && !strings.HasPrefix(text, "я:") {
		return nil, false
	}
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "я "), "я:"))
	parts := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
	if len(parts) == 0 {
		return nil, false
	}
	seen, out := map[int]bool{}, []int{}
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > count || seen[n-1] {
			return nil, false
		}
		seen[n-1] = true
		out = append(out, n-1)
	}
	return out, true
}

func ParseBillPeople(text string) (int, bool) {
	text = strings.TrimSpace(stripZizPrefix(strings.ToLower(text)))
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "нас "), "нас:"))
	n, err := strconv.Atoi(text)
	return n, err == nil && n >= 2 && n <= 100
}

func IsBillSummary(text string) bool {
	text = strings.TrimSpace(stripZizPrefix(strings.ToLower(text)))
	return text == "итог" || text == "считай"
}

func stripZizPrefix(text string) string {
	for _, prefix := range []string{"ziz,", "ziz:", "зиз,", "зиз:"} {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(text), prefix); ok {
			return rest
		}
	}
	return text
}

func FormatBillResult(r BillResult) string {
	if r.People > 0 && len(r.Shares) == 0 {
		return fmt.Sprintf("Итого %.0f ₸ — по %.0f ₸ на человека.", r.Total, roundMoney(r.Total/float64(r.People)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Итого %.0f ₸:", r.Total)
	for _, share := range r.Shares {
		fmt.Fprintf(&b, "\n- %s — %.0f ₸", share.Name, share.Total)
	}
	if r.Unclaimed > 0 {
		fmt.Fprintf(&b, "\n- ещё не разобрано: %.0f ₸", r.Unclaimed)
	}
	return b.String()
}
