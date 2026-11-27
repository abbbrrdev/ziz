package app

import (
	"testing"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/heroes"
)

func TestDeleteHeroDataAfterFeatureDisabled(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	s, err := heroes.OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.Create("tg:1", heroes.Hero{Name: "Star", Visibility: "me"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AppendMessage("tg:1", h.ID, heroes.Message{Role: "user", Text: "private"}); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{DataDir: dir, SecretKey: key}}
	n, err := a.deleteHeroData("tg:1")
	if err != nil || n == 0 {
		t.Fatalf("delete = %d %v", n, err)
	}
	s, err = heroes.OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("tg:1", h.ID); ok {
		t.Fatal("hero survived deletion")
	}
}
