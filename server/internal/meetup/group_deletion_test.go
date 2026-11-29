package meetup

import (
	"errors"
	"testing"
	"time"
)

func TestDeletedGroupBlocksWorkUntilCleanup(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	in := input(now)
	m, err := s.Create(in, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.MarkGroupDeleted(in.GroupID); err != nil {
		t.Fatal(err)
	}
	if len(s.DeletedGroups()) != 1 {
		t.Fatal("cleanup marker missing")
	}
	if _, err = s.Create(in, now); !errors.Is(err, ErrClosed) {
		t.Fatalf("create in removed group: %v", err)
	}
	if err = s.Vote(in.GroupID, m.ID, "tg:3", "first", now); !errors.Is(err, ErrClosed) {
		t.Fatalf("vote in removed group: %v", err)
	}
	if _, err = s.DeleteGroup(in.GroupID); err != nil {
		t.Fatal(err)
	}
	if len(s.DeletedGroups()) != 0 {
		t.Fatal("cleanup marker retained")
	}
}
