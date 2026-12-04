package app

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/group"
)

// Live WhatsApp test bugs: repeat «скинул» re-confirmed, the recipient could
// mark themselves as a payer, and a nameless author showed as «участник».
func TestGroupCollectionRepeatRecipientAndNamelessReplies(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	m.smart = map[string]*smartState{"wag:1@g.us": {Mode: "mention"}}
	m.contexts = map[string][]smartLine{}
	// Each clock read moves 10s forward, past the 5s per-author debounce.
	var tick atomic.Int64
	base := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m.a.clock = func() time.Time { return base.Add(time.Duration(tick.Add(1)) * 10 * time.Second) }
	creator := group.Message{Channel: "telegram", GroupID: "wag:1@g.us", Author: group.Author{ID: "wa:77010001111@s.whatsapp.net", Name: "Рауан"},
		Text: "Ziz, собери по 2000 на торт, переводить мне"}
	result, err := m.CollectionAction(context.Background(), creator, "create", "", "Торт", "", "", 6000, []string{"Рауан", "Ben"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	c := result.(group.Collection)
	if c.RecipientID != creator.Author.ID {
		t.Fatalf("«переводить мне» did not make the author the recipient: %+v", c)
	}
	for _, p := range c.Participants {
		if p.Name == "Рауан" || p.AuthorID == creator.Author.ID {
			t.Fatalf("recipient counted as payer: %+v", c.Participants)
		}
	}

	say := func(a group.Author, text string) {
		m.Incoming(group.Message{Channel: "telegram", GroupID: "wag:1@g.us", Author: a, Text: text, AddressedToZiz: true})
	}
	ben := group.Author{ID: "wa:77012223344@s.whatsapp.net", Name: "Ben"}
	say(ben, "скинул")
	waitForGroupReplies(t, ch, 1)
	say(ben, "скинул")
	waitForGroupReplies(t, ch, 2)
	say(creator.Author, "скинул")
	waitForGroupReplies(t, ch, 3)
	say(group.Author{ID: "wa:77015557356@s.whatsapp.net"}, "скинула")
	replies, _ := waitForGroupReplies(t, ch, 4)

	want := []string{"✅ Отметил: Ben", "Ben уже отмечен", "Ты получатель, тебе скидывают 🙂", "✅ Отметил: …7356"}
	for i, w := range want {
		if !strings.Contains(replies[i], w) {
			t.Errorf("reply %d = %q, want %q", i, replies[i], w)
		}
	}
	if strings.Count(strings.Join(replies, "\n"), "✅ Отметил: Ben") != 1 {
		t.Fatalf("Ben confirmed twice: %v", replies)
	}
	got, _ := m.store.Collection(c.GroupID, c.ID)
	for _, p := range got.Participants {
		if p.AuthorID == creator.Author.ID {
			t.Fatalf("recipient became a payer: %+v", got.Participants)
		}
	}
}

func TestCollectionSelfRecipient(t *testing.T) {
	cases := []struct {
		text, name string
		want       bool
	}{
		{"собери по 2000, переводить мне", "", true},
		{"скидывайте мне на каспи", "", true},
		{"собери на торт", "мне", true},
		{"собери на торт, переводить мне", "Аида", false},
		{"собери на торт", "", false},
	}
	for _, c := range cases {
		if got := collectionSelfRecipient(c.text, c.name); got != c.want {
			t.Errorf("collectionSelfRecipient(%q, %q) = %v, want %v", c.text, c.name, got, c.want)
		}
	}
}
