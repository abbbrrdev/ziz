package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

// newBoardgameTestSetup wires a real group.Store and a real sites.Service
// (both on temp dirs, no model filler needed — задача 50's meetup content
// is built directly) behind a boardgameManager, with a fake messenger
// channel standing in for Telegram/WhatsApp.
func newBoardgameTestSetup(t *testing.T) (*boardgameManager, *app) {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Almaty")
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	siteStore, err := sites.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	bgStore, err := boardgames.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: "ok"}
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	a := &app{
		cfg:             &config.Config{Groups: "live", GroupAllow: map[string]bool{"tgg:1": true}, GroupMaxDay: 100, Location: loc},
		log:             log,
		store:           st,
		agent:           ag,
		groups:          gs,
		sites:           sites.NewService(siteStore, nil, "https://ziz.example.kz"),
		boardgamesStore: bgStore,
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d := &dispatcher{ctx: ctx, a: a, queues: map[string]chan dispatchMsg{}, wg: &sync.WaitGroup{}}
	gm := newGroupManager(a, d)
	a.groupManager = gm
	gm.AddChannel("telegram", &fakeGroupChannel{})
	return newBoardgameManager(a, bgStore, gm), a
}

// TestBoardgameGroupPollAndLinkPageMergeIntoOneSummary is задача 50's
// central reuse claim end to end: a native group poll (internal/group) and
// a link page's RSVPs (internal/sites, Kind "meetup") are two independent
// vote sources for the same meetup, and boardgame_meetup_summary's merge
// must combine them into one tally instead of showing two separate ones.
func TestBoardgameGroupPollAndLinkPageMergeIntoOneSummary(t *testing.T) {
	mgr, a := newBoardgameTestSetup(t)
	options := []boardgames.Option{
		{Label: "Пятница", DateISO: time.Now().AddDate(0, 0, 7).Format("2006-01-02")},
		{Label: "Субсота", DateISO: time.Now().AddDate(0, 0, 8).Format("2006-01-02")},
	}
	msg := &group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Аян"}}
	created, err := mgr.Create(context.Background(), "tg:1", msg, "без алкоголя", options, true) // want_link=true: some friends aren't in this chat
	if err != nil {
		t.Fatal(err)
	}
	if created.Meetup.PollID == "" {
		t.Fatal("expected a group poll to be created")
	}
	if created.URL == "" {
		t.Fatal("want_link=true must also create a link page")
	}

	// Two friends vote in the group poll: option 0 (fri) and both options.
	if _, err := a.groups.Vote(created.Meetup.PollID, "tg:2", []int{0}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.groups.Vote(created.Meetup.PollID, "tg:3", []int{0, 1}); err != nil {
		t.Fatal(err)
	}

	// A friend not in the chat answers on the link page instead, picking
	// Субсота (index 1) and offering to host.
	slug := strings.TrimPrefix(created.URL, "https://ziz.example.kz/i/")
	if _, _, err := a.sites.Submit(slug, sites.RSVP{Name: "Дана", Options: []string{created.Meetup.Options[1].ID}, CanHost: true, HostNote: "у меня, Кабанбай батыра 10"}); err != nil {
		t.Fatal(err)
	}

	summary, err := mgr.Summary(context.Background(), "tg:1", created.Meetup.ID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Totals[0].Total() != 2 { // 2 poll votes for Пятница, no page votes
		t.Fatalf("Пятница total = %d, want 2: %#v", summary.Totals[0].Total(), summary.Totals)
	}
	if summary.Totals[1].Total() != 2 { // 1 poll vote + 1 page guest for Субсота
		t.Fatalf("Субсота total = %d, want 2: %#v", summary.Totals[1].Total(), summary.Totals)
	}
	if summary.Respondents != 3 { // 2 poll voters + 1 page guest
		t.Fatalf("respondents = %d, want 3", summary.Respondents)
	}
	if len(summary.HostOffers) != 1 || summary.HostOffers[0].Name != "Дана" {
		t.Fatalf("host offers = %#v", summary.HostOffers)
	}

	chosen, err := mgr.Choose(context.Background(), "tg:1", msg, created.Meetup.ID, "Субсота")
	if err != nil {
		t.Fatal(err)
	}
	if !chosen.Closed || chosen.ChosenID != created.Meetup.Options[1].ID {
		t.Fatalf("choose did not stick: %#v", chosen)
	}

	poll, ok := a.groups.Get(created.Meetup.PollID)
	if !ok || !poll.Closed {
		t.Fatalf("group poll must be closed after Choose: ok=%v closed=%v", ok, poll.Closed)
	}

	site, err := a.sites.Get("tg:1", slug)
	if err != nil {
		t.Fatal(err)
	}
	if site.Content.RSVP {
		t.Fatal("the link page's RSVP form must close once the organizer picked a time")
	}
	if len(site.Content.Notes) == 0 || !strings.Contains(site.Content.Notes[len(site.Content.Notes)-1].Text, "Субсота") {
		t.Fatalf("outcome note missing from the page: %#v", site.Content.Notes)
	}
}

func TestResolveMeetupOptionAcceptsIDLabelOrPosition(t *testing.T) {
	m := boardgames.Meetup{Options: []boardgames.Option{{ID: "fri", Label: "Пятница"}, {ID: "sat", Label: "Субсота"}}}
	for _, in := range []string{"sat", "Субсота", "субсота", "2"} {
		got, err := resolveMeetupOption(m, in)
		if err != nil || got != "sat" {
			t.Fatalf("resolveMeetupOption(%q) = %q, %v, want sat", in, got, err)
		}
	}
	if _, err := resolveMeetupOption(m, "воскресенье"); err == nil {
		t.Fatal("expected an error for an unknown option")
	}
}

func TestBoardgameCreateWithoutAGroupAlwaysMakesALinkPage(t *testing.T) {
	mgr, _ := newBoardgameTestSetup(t)
	options := []boardgames.Option{{Label: "Пятница", DateISO: time.Now().AddDate(0, 0, 7).Format("2006-01-02")}}
	created, err := mgr.Create(context.Background(), "tg:1", nil, "", options, false)
	if err != nil {
		t.Fatal(err)
	}
	if created.Meetup.PollID != "" {
		t.Fatal("no group message means no poll")
	}
	if created.URL == "" {
		t.Fatal("outside a group a link page must always be created")
	}
}
