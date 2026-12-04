package app

import (
	"github.com/rauan/ziz/internal/group"
	"testing"
)

func TestTelegramUsernameIndex(t *testing.T) {
	idx := newTelegramUsernameIndex()
	a := group.Author{ID: "tg:1", Name: "Анна"}
	idx.observe("one", a, "Anna")
	if got := idx.resolve("one", []string{"ANNA", "unknown"}); len(got) != 1 || got[0] != a {
		t.Fatalf("resolved = %+v", got)
	}
	if got := idx.resolve("other", []string{"anna"}); len(got) != 0 {
		t.Fatalf("cross-group = %+v", got)
	}
	idx.observe("one", group.Author{ID: "tg:2"}, "anna")
	if got := idx.resolve("one", []string{"anna"}); len(got) != 0 {
		t.Fatalf("ambiguous = %+v", got)
	}
	idx.observe("one", a, "newname")
	if got := idx.resolve("one", []string{"newname"}); len(got) != 1 || got[0] != a {
		t.Fatalf("renamed = %+v", got)
	}
}
