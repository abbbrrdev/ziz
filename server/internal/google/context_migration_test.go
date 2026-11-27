package google

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/crypt"
)

func TestLegacyTokenMigration(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	plain, err := json.Marshal(Token{AccessToken: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	old, err := crypt.Encrypt(key, plain)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"owner": old})
	if err := os.WriteFile(filepath.Join(dir, "google.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	wrong := make([]byte, 32)
	wrong[0] = 1
	if _, err := Open(dir, Config{}, wrong, nil); err == nil {
		t.Fatal("wrong key accepted")
	}
	unchanged, err := os.ReadFile(filepath.Join(dir, "google.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != string(b) {
		t.Fatal("wrong key changed legacy file")
	}
	s, err := Open(dir, Config{}, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.tokens["owner"].AccessToken != "secret" {
		t.Fatal("legacy token lost")
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(filepath.Join(dir, "google.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "owner") || strings.Contains(string(b), "secret") {
		t.Fatal("metadata or secret exposed")
	}
	var stored map[string]string
	if err := crypt.LoadJSON(filepath.Join(dir, "google.json"), key, "google", &stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored["owner"], "ziz2:") {
		t.Fatal("token not migrated")
	}
	if _, err := crypt.DecryptContext(key, "connector", stored["owner"]); err == nil {
		t.Fatal("wrong context accepted")
	}
	if _, err := Open(dir, Config{}, key, nil); err != nil {
		t.Fatal(err)
	}
}
