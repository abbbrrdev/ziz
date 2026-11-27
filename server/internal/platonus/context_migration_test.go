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
	var rows []Credential
	if err := json.Unmarshal(b, &rows); err != nil {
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
