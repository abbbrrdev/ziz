package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rauan/ziz/internal/group"
)

func TestGroupCollectionSelfReportRouting(t *testing.T) {
	for _, mode := range []string{"smart", "mention"} {
		t.Run(mode, func(t *testing.T) {
			m, ch, _, cancel := newGroupTestManager(t, "live")
			defer cancel()
			local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"addressed\":true,\"confidence\":0.99}"}}]}`))
			}))
			defer local.Close()
			m.a.cfg.LocalURL, m.a.cfg.LocalModel = local.URL, "test"
			m.smart = map[string]*smartState{"tgg:1": {Mode: mode}}
			m.contexts = map[string][]smartLine{}
			creator := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Организатор"}}
			result, err := m.CollectionAction(context.Background(), creator, "create", "", "Подарок", "tg:1", "", 5000, nil, "", false)
			if err != nil {
				t.Fatal(err)
			}
			collection := result.(group.Collection)
			report := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:2", Name: "Аня"}, Text: "скинула"}
			m.Incoming(report)
			if mode == "smart" {
				waitForGroupReplies(t, ch, 1)
			} else {
				// The addressed message is queued after the unaddressed one, ensuring
				// the worker has processed both before checking the persisted state.
				report.AddressedToZiz = true
				m.Incoming(report)
				waitForGroupReplies(t, ch, 1)
			}
			got, err := m.store.Collection("tgg:1", collection.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Participants) != 1 || !got.Participants[0].Paid || got.Participants[0].AuthorID != "tg:2" {
				t.Fatalf("participants = %+v", got.Participants)
			}
			replies, _ := ch.snapshot()
			if len(replies) != 1 {
				t.Fatalf("unexpected replies: %v", replies)
			}
		})
	}
}

func TestGroupCollectionMentionIgnoresUnaddressedSelfReport(t *testing.T) {
	m, ch, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	m.smart = map[string]*smartState{"tgg:1": {Mode: "mention"}}
	m.contexts = map[string][]smartLine{}
	creator := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Организатор"}}
	result, err := m.CollectionAction(context.Background(), creator, "create", "", "Подарок", "tg:1", "", 5000, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	m.Incoming(group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:2", Name: "Аня"}, Text: "скинула"})
	// An addressed message from a different author acts as a queue barrier.
	m.Incoming(group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:3", Name: "Бек"}, Text: "привет", AddressedToZiz: true})
	waitForGroupReplies(t, ch, 1)
	got, err := m.store.Collection("tgg:1", result.(group.Collection).ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, participant := range got.Participants {
		if participant.Paid {
			t.Fatalf("unaddressed report recorded: %+v", got.Participants)
		}
	}
}

func TestGroupCollectionRecipientMustBeChannelIdentified(t *testing.T) {
	m, _, _, cancel := newGroupTestManager(t, "live")
	defer cancel()
	ctx := context.Background()
	creator := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:1", Name: "Создатель"}}
	result, err := m.CollectionAction(ctx, creator, "create", "", "Подарок", "", "Аня", 1000, []string{"Бек"}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	id := result.(group.Collection).ID
	if _, err = m.CollectionAction(ctx, creator, "bind_recipient", id, "", "", "", 0, nil, "", false); err == nil {
		t.Fatal("unidentified recipient accepted")
	}
	creator.ReplyAuthor = group.Author{ID: "tg:2", Name: "Аня"}
	intruder := creator
	intruder.Author.ID = "tg:3"
	if _, err = m.CollectionAction(ctx, intruder, "bind_recipient", id, "", "", "", 0, nil, "", false); err == nil {
		t.Fatal("non-creator bound recipient")
	}
	if _, err = m.CollectionAction(ctx, creator, "bind_recipient", id, "", "", "", 0, nil, "", false); err != nil {
		t.Fatal(err)
	}
	recipient := group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:2", Name: "Аня"}, ReplyAuthor: group.Author{ID: "tg:4", Name: "Бек"}}
	if _, err = m.CollectionAction(ctx, recipient, "mark", id, "", "", "", 0, nil, "Бек", false); err != nil {
		t.Fatal(err)
	}
	creator.MentionedAuthors = []group.Author{{ID: "tg:4", Name: "Другой"}}
	if _, err = m.CollectionAction(ctx, creator, "bind_recipient", id, "", "", "", 0, nil, "", false); err == nil {
		t.Fatal("ambiguous recipient accepted")
	}
}
