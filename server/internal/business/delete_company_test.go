package business

import "testing"

func TestDeleteCompanyLegacyStateScoped(t *testing.T) {
	s, err := Open(t.TempDir(), 7, testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Connection{{ID: "one", UserID: 1}, {ID: "two", UserID: 1}} {
		if err = s.UpsertConnection(c); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []Message{{ID: 1, ConnectionID: "one", ChatID: 11, Text: "a"}, {ID: 2, ConnectionID: "one", ChatID: 12, Text: "b"}, {ID: 3, ConnectionID: "two", ChatID: 12, Text: "c"}} {
		if err = s.PutMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	s.disk.Exclusions = []exclusion{{OwnerID: 1, ChatID: 11, Name: "one"}, {OwnerID: 1, ChatID: 12, Name: "shared"}}
	s.disk.Drafts = []Draft{{ID: "d1", OwnerID: 1, ConnectionID: "one", ChatID: 11}, {ID: "d2", OwnerID: 1, ConnectionID: "two", ChatID: 12}}
	s.disk.Away = []away{{OwnerID: 1, DraftID: "d1"}, {OwnerID: 1, DraftID: "d2"}}
	if err = s.DeleteCompanyMessages(1, "one"); err != nil {
		t.Fatal(err)
	}
	if len(s.disk.Exclusions) != 1 || s.disk.Exclusions[0].ChatID != 12 {
		t.Fatal("legacy exclusions not scoped")
	}
	if len(s.disk.Away) != 1 || s.disk.Away[0].DraftID != "d2" {
		t.Fatal("editing state not scoped")
	}
	if len(s.disk.Messages) != 1 || s.disk.Messages[0].ConnectionID != "two" {
		t.Fatal("other company messages lost")
	}
}
