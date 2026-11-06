package twogis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("q") != "грузинский ресторан" || q.Get("key") != "k" || q.Get("location") != "71.43,51.13" {
			t.Errorf("query = %v", q)
		}
		w.Write([]byte(`{"meta":{"code":200},"result":{"items":[{
			"id":"70000001_abc","name":"Хинкальная","address_name":"Кунаева, 10",
			"point":{"lat":51.12,"lon":71.42},
			"reviews":{"general_rating":"4.7","general_review_count":312},
			"contact_groups":[{"contacts":[
				{"type":"phone","value":"+77172000000","text":"+7 (7172) 00-00-00"},
				{"type":"whatsapp","value":"https://wa.me/77011234567","text":"WhatsApp"},
				{"type":"website","value":"http://link.2gis.ru/x","text":"hinkali.kz"}]}],
			"schedule":{"Fri":{"working_hours":[{"from":"11:00","to":"23:00"}]}}}]}}`))
	}))
	defer srv.Close()

	c := New("k")
	c.BaseURL = srv.URL
	fri := time.Date(2026, 11, 6, 13, 0, 0, 0, time.UTC)
	ps, err := c.Search(context.Background(), "грузинский ресторан", 51.13, 71.43, 20000, 5, fri)
	if err != nil || len(ps) != 1 {
		t.Fatalf("ps=%v err=%v", ps, err)
	}
	p := ps[0]
	if p.WhatsApp != "+77011234567" || p.Phones[0] != "+77172000000" || p.Rating != 4.7 || p.Hours != "11:00–23:00" ||
		p.URL != "https://2gis.kz/firm/70000001" || p.Website != "hinkali.kz" {
		t.Fatalf("place = %+v", p)
	}
}

func TestNoKey(t *testing.T) {
	if _, err := New("").Search(context.Background(), "x", 0, 0, 0, 1, time.Now()); err != ErrNoKey {
		t.Fatal(err)
	}
}
