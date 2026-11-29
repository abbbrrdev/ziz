package group

import (
	"testing"
	"time"
)

func TestWithdrawVoteRemovesOnlyVoter(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Create("group", "telegram", "native", "Когда?", []string{"один", "два"}, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Vote(p.ID, "first", []int{0}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Vote(p.ID, "second", []int{1}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.WithdrawVote(p.ID, "first"); err != nil {
		t.Fatal(err)
	}
	result, err := s.Result(p.ID)
	if err != nil || result.Voters != 1 || result.Votes[1] != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
