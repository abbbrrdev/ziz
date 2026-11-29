package businessmode

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSetupPersistsAndRequiresOwnerConfirmation(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{5}, 32)
	store, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	s, err := OpenSetup(dir, key, store)
	if err != nil {
		t.Fatal(err)
	}
	name, ok := CompanyName("я барбершоп Тест")
	if !ok || name != "Тест" {
		t.Fatal(name, ok)
	}
	if _, err = s.Begin(1, "connection", name); err != nil {
		t.Fatal(err)
	}
	answers := []string{"Астана, адрес", "ежедневно 10–20", "Стрижка — 6000 — 60 мин\nБорода — 3000 — 30 мин", "Алия, Тимур", "вежливо", "@admin", "запись и перенос"}
	for i, a := range answers {
		_, ready, handled, e := s.Input(1, "connection", a)
		if e != nil || !handled || ready != (i == len(answers)-1) {
			t.Fatalf("step %d: %v %v %v", i, ready, handled, e)
		}
	}
	if _, ok = store.Get(1, "connection"); ok {
		t.Fatal("draft was saved before confirmation")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "business_setup.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("Астана")) {
		t.Fatal("draft plaintext")
	}
	s, err = OpenSetup(dir, key, store)
	if err != nil {
		t.Fatal(err)
	}
	token, ok := s.Token(1, "connection")
	if !ok {
		t.Fatal("missing token after restart")
	}
	if err = s.Confirm(2, "connection", token); err == nil {
		t.Fatal("another owner confirmed")
	}
	if err = s.Confirm(1, "connection", "wrong"); err == nil {
		t.Fatal("wrong token confirmed")
	}
	if err = s.Confirm(1, "connection", token); err != nil {
		t.Fatal(err)
	}
	if err = s.Confirm(1, "connection", token); err == nil {
		t.Fatal("confirmation reused")
	}
	p, ok := store.Get(1, "connection")
	if !ok || len(p.Services) != 2 || p.Permission != Reschedule || p.Services[0].Price != "6000 ₸" {
		t.Fatalf("bad profile: %+v", p)
	}
	if _, handled, e := s.Command(2, "connection", "выключи Ziz для клиентов"); !handled || e != nil {
		t.Fatal(handled, e)
	}
	p, _ = store.Get(1, "connection")
	if p.Disabled {
		t.Fatal("another owner disabled profile")
	}
	if _, _, e := s.Command(1, "connection", "измени цену стрижки на 7000"); e != nil {
		t.Fatal(e)
	}
	p, _ = store.Get(1, "connection")
	if p.Services[0].Price != "7000 ₸" {
		t.Fatal(p.Services)
	}
	if _, _, e := s.Command(1, "connection", "выключи Ziz для клиентов"); e != nil {
		t.Fatal(e)
	}
	p, _ = store.Get(1, "connection")
	if !p.Disabled {
		t.Fatal("not disabled")
	}
}
func TestSetupRejectsInvalidPrices(t *testing.T) {
	for _, text := range []string{"Стрижка — 6000", "Стрижка — 6000 — 0", "Стрижка — -1 — 60"} {
		if _, err := ParseServices(text); err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
}
