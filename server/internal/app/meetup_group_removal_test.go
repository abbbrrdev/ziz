package app

import (
	"testing"
	"time"

	"encoding/json"
	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/pending"
)

func TestForgetGroupOnlyDeletesItsMeetupsPollsAndActions(t *testing.T) {
	groups, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	st, err := meetup.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	groups.a.actions, err = action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	groups.a.pending, err = pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newMeetupManager(groups.a, st, groups)
	now := time.Now()
	create := func(id string) (string, string, string) {
		t.Helper()
		m, err := st.Create(meetup.Input{GroupID: id, Organizer: "tg:1", Activity: "футбол", District: "центр", Slots: []meetup.Slot{{ID: "a", StartsAt: now.Add(72 * time.Hour)}, {ID: "b", StartsAt: now.Add(73 * time.Hour)}}}, now)
		if err != nil {
			t.Fatal(err)
		}
		poll, err := groups.store.Create(id, "telegram", "", "опрос", []string{"a", "b"}, false, now)
		if err != nil {
			t.Fatal(err)
		}
		if err = st.BindPoll(id, m.ID, "tg:1", "telegram", poll.ID); err != nil {
			t.Fatal(err)
		}
		_, acts, err := groups.a.actions.CreateBatch(id, id, "tg:1", "", "options", "Место", []string{"A"}, []string{"a"})
		if err != nil {
			t.Fatal(err)
		}
		return m.ID, poll.ID, acts[0].ID
	}
	makePending := func(group string) (string, string) {
		p, _, err := groups.a.pending.Create("tg:1", "meetup_booking", group, json.RawMessage(`{"x":1}`), "booking")
		if err != nil {
			t.Fatal(err)
		}
		batch, _, err := groups.a.actions.CreateBatch("tg:1", "", "", "", "button_confirm", "booking", []string{"yes"}, []string{"да"})
		if err != nil {
			t.Fatal(err)
		}
		if err = groups.a.pending.BindBatch(p.ID, batch.ID); err != nil {
			t.Fatal(err)
		}
		return p.ID, batch.ID
	}
	pending1, batch1 := makePending("tgg:1")
	pending2, batch2 := makePending("tgg:2")
	id1, p1, a1 := create("tgg:1")
	id2, p2, a2 := create("tgg:2")
	if err = mgr.forgetGroup("tgg:1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := groups.a.pending.Get(pending1); ok {
		t.Fatal("personal pending for removed group retained")
	}
	if _, ok := groups.a.pending.Get(pending2); !ok {
		t.Fatal("personal pending for other group removed")
	}
	if _, ok := groups.a.actions.Batch(batch1); ok {
		t.Fatal("personal action for removed group retained")
	}
	if _, ok := groups.a.actions.Batch(batch2); !ok {
		t.Fatal("personal action for other group removed")
	}
	if _, ok := st.Get("tgg:1", id1); ok {
		t.Fatal("group 1 meetup retained")
	}
	if _, ok := groups.store.Get(p1); ok {
		t.Fatal("group 1 poll retained")
	}
	if _, err = groups.a.actions.Resolve(a1, "tgg:1", "tgg:1", "tg:1"); err == nil {
		t.Fatal("group 1 action retained")
	}
	if _, ok := st.Get("tgg:2", id2); !ok {
		t.Fatal("group 2 meetup removed")
	}
	if _, ok := groups.store.Get(p2); !ok {
		t.Fatal("group 2 poll removed")
	}
	if _, err = groups.a.actions.Resolve(a2, "tgg:2", "tgg:2", "tg:1"); err != nil {
		t.Fatal("group 2 action removed", err)
	}
}
