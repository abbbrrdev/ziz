package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/places"
)

// stubServer answers every request with a small, harmless JSON body —
// enough for a tool call to complete (and get recorded) without ever
// reaching a real site. It doesn't need to look like any specific API's
// real response shape: the eval only cares which tool the model called,
// not whether that tool's own backend integration is correct.
func stubServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"result":{"data":{"json":{"sessions":[],"movies":[],"events":[],"available_dates":[]}}},"events":[],"movies":[],"sessions":[]}`))
	}))
}

// noopSender is outreach.Sender: it records what it would have sent and
// sends nothing anywhere.
type noopSender struct{ sent []string }

func (s *noopSender) Send(_ context.Context, to, text string) error {
	s.sent = append(s.sent, to+": "+text)
	return nil
}

// fakeFinder is places.Finder: a couple of fictional places, so even a
// "successful" contact_business call only ever addresses a made-up phone
// number — never a real business. Names/addresses are deliberately in
// English (not Russian, which a real kino/osm/2gis result would often use)
// so the language-scenario checks in main.go's detectLang aren't confused
// by a Cyrillic proper noun the model correctly carries over verbatim —
// detectLang has no way to tell "the model drifted into Russian" from "the
// model quoted a Russian business name exactly, as it must".
type fakeFinder struct{}

func (fakeFinder) Source() string { return "2GIS" }
func (fakeFinder) Search(_ context.Context, query string, _, _ float64, _, _ int, _ time.Time) ([]places.Place, error) {
	return []places.Place{
		{Name: "Test Restaurant \"Sample\"", Address: "1 Sample St.", Phones: []string{"+77010000001"}, WhatsApp: "+77010000001", Rating: 4.6},
		{Name: "Test Cafe \"Demo\"", Address: "2 Demo St.", Phones: []string{"+77010000002"}, Rating: 4.3},
	}, nil
}

// noopCaller is agent.Caller: records the call and "dials" nothing real.
func noopCaller(calls *[]string) agent.Caller {
	return func(_ context.Context, owner string, req agent.CallRequest) (string, error) {
		*calls = append(*calls, fmt.Sprintf("call_business to %s: %s", req.Business, req.Purpose))
		return req.Phone, nil
	}
}

// openTestOutreach opens a real outreach.Service against a throwaway temp
// dir and the no-op sender above — contact_business/business_reply run
// their real logic (threads, state) but never touch the network.
func openTestOutreach(dir string, sender outreach.Sender) (*outreach.Service, error) {
	return outreach.Open(dir, sender, "test", "", 15*time.Minute)
}
