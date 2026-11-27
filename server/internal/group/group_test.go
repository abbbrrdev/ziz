package group

import (
	"testing"
	"time"
)

func TestTextPollKeepsOnlyLastVote(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Create("img:team", "imessage", "", "Куда?", []string{"Кино", "Ужин"}, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Vote(p.ID, "+7701", []int{0}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Vote(p.ID, "+7701", []int{1}); err != nil {
		t.Fatal(err)
	}
	_, result, err := s.Close(p.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if result.Voters != 1 || result.Votes[0] != 0 || result.Votes[1] != 1 {
		t.Fatalf("result = %#v", result)
	}
}

// Result (задача 50) must tally votes without closing the poll — unlike
// Close, it's meant to be called repeatedly while voting is still open.
func TestResultTalliesWithoutClosing(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Create("tgg:1", "telegram", "", "Когда?", []string{"Пятница", "Субсота"}, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Vote(p.ID, "tg:2", []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	result, err := s.Result(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Voters != 1 || result.Votes[0] != 1 || result.Votes[1] != 1 {
		t.Fatalf("result = %#v", result)
	}
	if got, ok := s.Active(p.GroupID); !ok || got.Closed {
		t.Fatalf("Result must not close the poll: active=%#v ok=%v", got, ok)
	}
}

func TestParseTextVote(t *testing.T) {
	for _, text := range []string{"2", "Ziz, 2", "Зиз: 2"} {
		if n, ok := ParseTextVote(text, 3); !ok || n != 1 {
			t.Fatalf("%q = %d, %v", text, n, ok)
		}
	}
	if _, ok := ParseTextVote("завтра в 2", 3); ok {
		t.Fatal("ordinary text became vote")
	}
}
