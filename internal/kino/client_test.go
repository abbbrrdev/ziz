package kino

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sessionsJSON = `[{"result":{"data":{"json":{"sessions":[
 {"session":{"id":2,"session_id":7003728,"adult":1800,"child":0,"student":1500,"vip":0,"hour":"12","minutes":"25","lang_label":"-","is_3_d":false,"is_imax":true,"provider_link":null},
  "cinema":{"id":823,"name":"Chaplin MEGA Silk Way","address":"пр. Кабанбай батыра, 62"},"hall":{"name":"Зал 11"}},
 {"session":{"id":1,"session_id":7003727,"adult":1500,"child":0,"student":1300,"vip":0,"hour":"10","minutes":"20","lang_label":"КАЗ","provider_link":""},
  "cinema":{"id":823,"name":"Chaplin MEGA Silk Way","address":""},"hall":{"name":"Зал 8"}},
 {"session":{"id":3,"session_id":5,"adult":2000,"hour":"9","minutes":"0"},
  "cinema":{"id":71,"name":"Kinopark 6 Keruencity Astana"},"hall":{"name":"Зал 6"}}
],"available_dates":[]}}}}]`

func TestSessions(t *testing.T) {
	var gotCity, gotProc string
	var gotInput map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("city")
		gotCity = c.Value
		gotProc = strings.TrimPrefix(r.URL.Path, "/api/trpc/")
		_ = json.Unmarshal([]byte(r.URL.Query().Get("input")), &gotInput)
		w.Write([]byte(sessionsJSON))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	date := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	ss, err := c.Sessions(context.Background(), CityAstana, 12047, date)
	if err != nil {
		t.Fatal(err)
	}
	if gotCity != "1" || gotProc != "sessions.getSessions" {
		t.Fatalf("city=%s proc=%s", gotCity, gotProc)
	}
	in := gotInput["0"].(map[string]any)["json"].(map[string]any)
	if in["date"] != "2026-11-04" || in["id"].(float64) != 12047 {
		t.Fatalf("bad input %v", in)
	}
	if len(ss) != 3 || ss[0].Time != "09:00" || ss[1].Time != "10:20" || ss[2].Format != "IMAX" {
		t.Fatalf("unexpected sessions: %+v", ss)
	}
	want := srv.URL + "/ru/movie/12047/tickets/7003727?cinemaId=823&cityId=1"
	if ss[1].BuyURL != want || ss[1].Student != 1300 || ss[1].Lang != "КАЗ" {
		t.Fatalf("session 10:20 = %+v", ss[1])
	}
	if f := FilterSessions(ss, "10:00", "chaplin"); len(f) != 2 {
		t.Fatalf("filter: %+v", f)
	}
	if f := FilterSessions(ss, "9:30", ""); len(f) != 2 {
		t.Fatalf("filter 9:30: %+v", f)
	}
}

func TestRetryOn503(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(`[{"result":{"data":{"json":[{"id":12388,"name":"Бажа кинода","name_origin":"Bazha kinoda","age_restriction":16,"duration":100,"genres":[{"title":"комедия"}],"premiere_kaz":"2026-10-29T00:00:00Z"}]}}}]`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ms, err := c.Movies(context.Background(), CityAstana, time.Now(), time.Now())
	if err != nil || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	if len(ms) != 1 || ms[0].Premiere != "2026-10-29" || ms[0].Genres[0] != "комедия" {
		t.Fatalf("%+v", ms)
	}
	if len(FindMovie(ms, "BAZHA")) != 1 || len(FindMovie(ms, "дюна")) != 0 {
		t.Fatal("FindMovie")
	}
}
