package platonus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/crypt"
)

func TestLegacyPasswordMigration(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	old, err := crypt.Encrypt(key, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal([]Credential{{Owner: "owner", Password: old}})
	path := filepath.Join(dir, "platonus.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	wrong := make([]byte, 32)
	wrong[0] = 1
	if _, err := Open(dir, wrong); err == nil {
		t.Fatal("wrong key accepted")
	}
	unchanged, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != string(b) {
		t.Fatal("wrong key changed legacy file")
	}
	s, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if s.rows[0].Password != "secret" {
		t.Fatal("legacy password lost")
	}
	if err := s.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "owner") || strings.Contains(string(b), "secret") {
		t.Fatal("metadata or secret exposed")
	}
	var rows []Credential
	if err := crypt.LoadJSON(path, key, "platonus", &rows); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rows[0].Password, "ziz2:") {
		t.Fatal("password not migrated")
	}
	if _, err := crypt.DecryptContext(key, "google", rows[0].Password); err == nil {
		t.Fatal("wrong context accepted")
	}
	if _, err := Open(dir, key); err != nil {
		t.Fatal(err)
	}
}
