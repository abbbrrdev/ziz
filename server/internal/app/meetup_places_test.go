package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/places"
)

type meetupTestFinder struct {
	calls int
	query string
}

func (f *meetupTestFinder) Source() string { return "2GIS" }
func (f *meetupTestFinder) Search(_ context.Context, query string, _, _ float64, _, _ int, _ time.Time) ([]places.Place, error) {
	f.calls++
	f.query = query
	return []places.Place{{ID: "source-a", Name: "Поле А", Address: "Центр 1", Phones: []string{"+77001112233"}}, {ID: "source-b", Name: "Поле Б", Address: "Центр 2"}, {ID: "source-c", Name: "Поле В", Address: "Центр 3"}, {ID: "source-d", Name: "Поле Г"}}, nil
}

func TestMeetupPlacesAreServerOwnedAndOrganizerSelected(t *testing.T) {
	ctx := context.Background()
	a, d, _ := newConfirmTestApp(t, &scriptedLLM{}, &fakeSender{})
	a.cfg.Meetup = true
	a.cfg.Groups = "live"
	a.cfg.GroupMaxDay = 100
	a.cfg.DefaultCity = 1
	a.cfg.Buttons = true
	var err error
	a.cfg.Location, err = time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	a.groups, err = group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	gm := newGroupManager(a, d)
	gm.AddChannel("telegram", &fakeGroupChannel{})
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	m := newMeetupManager(a, st, gm)
	a.meetup = m
	finder := &meetupTestFinder{}
	m.finder = finder
	now := time.Now()
	msg := group.Message{Channel: "telegram", GroupID: "tgg:-123", Author: group.Author{ID: "tg:42"}}
	meeting, err := st.Create(meetup.Input{GroupID: msg.GroupID, Organizer: msg.Author.ID, Activity: "футбол", District: "центр", Budget: 1000, Slots: []meetup.Slot{{ID: "1", StartsAt: now.Add(72 * time.Hour)}, {ID: "2", StartsAt: now.Add(73 * time.Hour)}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	poll, err := gm.CreatePoll(ctx, msg, "Когда?", []string{"Первый", "Второй"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.BindPoll(msg.GroupID, meeting.ID, msg.Author.ID, poll.Channel, poll.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = m.FindPlaces(ctx, msg, meeting.ID); !errors.Is(err, meetup.ErrClosed) {
		t.Fatalf("open meeting returned %v", err)
	}
	if finder.calls != 0 {
		t.Fatal("searched before deadline")
	}
	if err = st.Vote(msg.GroupID, meeting.ID, "tg:42", "1", now); err != nil {
		t.Fatal(err)
	}
	if _, err = st.Close(msg.GroupID, meeting.ID, meeting.Deadline); err != nil {
		t.Fatal(err)
	}
	other := msg
	other.Author.ID = "tg:43"
	if _, err = m.FindPlaces(ctx, other, meeting.ID); !errors.Is(err, meetup.ErrOrganizer) {
		t.Fatalf("other member searched: %v", err)
	}
	if finder.calls != 0 {
		t.Fatal("other member invoked finder")
	}
	got, err := m.FindPlaces(ctx, msg, meeting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finder.calls != 1 || finder.query != "футбол центр" || len(got) != 3 {
		t.Fatalf("finder=%+v results=%+v", finder, got)
	}
	if got[0].ID == "source-a" || got[0].ID == "" {
		t.Fatal("venue id was not issued by server")
	}
	if _, err = m.ChoosePlace(ctx, msg, meeting.ID, got[0].ID); err == nil {
		t.Fatal("model chose a place without a button")
	}
	if _, err = m.ChoosePlace(ctx, msg, meeting.ID, "invented"); err == nil {
		t.Fatal("invented venue accepted")
	}
	if _, err = a.actions.ResolveNumber(msg.GroupID, msg.GroupID, "tg:43", "1"); err == nil {
		t.Fatal("other person resolved organizer card")
	}
	if _, err = a.actions.ResolveNumber("tgg:-999", "tgg:-999", msg.Author.ID, "1"); err == nil {
		t.Fatal("other group resolved card")
	}
	selected, err := a.actions.ResolveNumber(msg.GroupID, msg.GroupID, msg.Author.ID, "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.actions.Resolve(selected.ID, msg.GroupID, msg.GroupID, "tg:43"); !errors.Is(err, action.ErrForbidden) {
		t.Fatalf("foreign author action resolve: %v", err)
	}
	if _, err = a.actions.Resolve("invented", msg.GroupID, msg.GroupID, msg.Author.ID); !errors.Is(err, action.ErrNotFound) {
		t.Fatalf("invented action: %v", err)
	}
	if text, handled := m.selectAction(ctx, selected); !handled || text != "[internal note — place selected and attendance poll sent; ask whether the organizer wants booking details]" {
		t.Fatalf("selection: handled=%v text=%q", handled, text)
	}
	saved, ok := st.Get(msg.GroupID, meeting.ID)
	if !ok || saved.SelectedVenue != got[0].ID || saved.RSVPPollID == "" {
		t.Fatalf("selection state: %+v", saved)
	}
}
