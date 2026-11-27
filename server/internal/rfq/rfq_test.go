package rfq

import (
	"strings"
	"testing"
	"time"
)

func openTestStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, &now
}

func testRFQ(t *testing.T, s *Store) RFQ {
	t.Helper()
	r, err := s.Create("tg:1", Brief{Date: "2026-11-14", Time: "19:00", People: 15, Budget: 150000, Area: "центр"}, []Venue{
		{Name: "Первый", WhatsApp: "+77011111111", Rating: 4.2},
		{Name: "Второй", Phone: "+77012222222", Rating: 4.8},
		{Name: "Третий", WhatsApp: "+77013333333", Rating: 4.5},
	}, s.now().Add(3*time.Hour), "t1")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestParseQuoteTypicalRestaurantReply(t *testing.T) {
	q := ParseQuote("Хинкальная", "whatsapp", "На субботу есть, депозит 50 тыс, банкетное меню от 12 тыс на человека. Свой алкоголь можно, торт и музыка тоже.", time.Now())
	if q.Available != "yes" || q.Deposit != 50000 || q.PricePerPerson != 12000 {
		t.Fatalf("quote = %+v", q)
	}
	for _, want := range []string{"свой алкоголь", "торт", "музыка"} {
		if !contains(q.Conditions, want) {
			t.Fatalf("conditions = %v, missing %q", q.Conditions, want)
		}
	}
}

func TestRankMarksBestPriceAndConditions(t *testing.T) {
	r := RFQ{Brief: Brief{People: 10}, Venues: []Venue{{ID: "a", Name: "Дешево", Rating: 4}, {ID: "b", Name: "Условия", Rating: 4.8}, {ID: "c", Name: "Нет мест"}}, Quotes: []Quote{
		{VenueID: "a", Available: "yes", PricePerPerson: 9000},
		{VenueID: "b", Available: "yes", PricePerPerson: 11000, Conditions: []string{"свой алкоголь", "торт", "музыка"}},
		{VenueID: "c", Available: "no"},
	}}
	ranked := Rank(r)
	var price, conditions string
	for _, x := range ranked {
		if x.BestPrice {
			price = x.Venue.Name
		}
		if x.BestConditions {
			conditions = x.Venue.Name
		}
	}
	if price != "Дешево" || conditions != "Условия" {
		t.Fatalf("price=%q conditions=%q ranked=%+v", price, conditions, ranked)
	}
}

func TestStoreRoutesQuoteDeadlineAndChoice(t *testing.T) {
	s, now := openTestStore(t)
	r := testRFQ(t, s)
	first := r.Venues[0]
	if _, err := s.SetVenueContact(r.ID, first.ID, "whatsapp", "b123", ""); err != nil {
		t.Fatal(err)
	}
	found, venue, ok := s.FindByThread("b123")
	if !ok || found.ID != r.ID || venue.ID != first.ID {
		t.Fatalf("thread route = %+v %+v %v", found, venue, ok)
	}
	if _, err := s.RecordQuote(r.ID, first.ID, Quote{Available: "yes", PricePerPerson: 12000, Raw: "есть"}); err != nil {
		t.Fatal(err)
	}
	if due := s.Due(*now); len(due) != 0 {
		t.Fatalf("due early = %+v", due)
	}
	*now = now.Add(3 * time.Hour)
	if due := s.Due(*now); len(due) != 1 || due[0].ID != r.ID {
		t.Fatalf("due = %+v", due)
	}
	if _, err := s.MarkCompared(r.ID); err != nil {
		t.Fatal(err)
	}
	if due := s.Due(*now); len(due) != 0 {
		t.Fatalf("compared RFQ still due = %+v", due)
	}
	chosen, v, err := s.Choose("tg:1", r.ID, "1")
	if err != nil || chosen.Status != StatusChosen || v.ID != first.ID {
		t.Fatalf("choice = %+v %+v %v", chosen, v, err)
	}
}

func TestActiveRFQLimitAndPersistence(t *testing.T) {
	s, _ := openTestStore(t)
	_ = testRFQ(t, s)
	_ = testRFQ(t, s)
	if _, err := s.Create("tg:1", Brief{Date: "2026-11-14", Time: "19:00", People: 2}, []Venue{{Name: "A"}, {Name: "B"}}, time.Now().Add(time.Hour), "t"); err == nil {
		t.Fatal("third active rfq must fail")
	}
	if _, err := Open(strings.TrimSuffix(s.path, "/rfq.json"), []byte("01234567890123456789012345678901")); err != nil {
		t.Fatalf("reopen: %v", err)
	}
}

func contains(in []string, want string) bool {
	for _, got := range in {
		if got == want {
			return true
		}
	}
	return false
}
