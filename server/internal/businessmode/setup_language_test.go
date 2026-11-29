package businessmode

import (
	"bytes"
	"strings"
	"testing"
)

func TestSetupLanguage(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{1}, 32)
	store, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	s, err := OpenSetup(dir, key, store)
	if err != nil {
		t.Fatal(err)
	}
	text, err := s.Begin(1, "conn", "Salon", "kk")
	if err != nil || !strings.Contains(text, "мекенжайы") {
		t.Fatalf("%q %v", text, err)
	}
	text, _, _, err = s.Input(1, "conn", "Astana", "en")
	if err != nil || !strings.Contains(text, "hours") {
		t.Fatalf("%q %v", text, err)
	}
}
