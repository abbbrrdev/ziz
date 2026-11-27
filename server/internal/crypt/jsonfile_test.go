package crypt

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testRecord struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

func TestSaveLoadJSONRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	key := testKey()
	want := testRecord{Name: "секрет", N: 42}
	if err := SaveJSON(path, key, "test", want); err != nil {
		t.Fatal(err)
	}
	var got testRecord
	if err := LoadJSON(path, key, "test", &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSaveJSONNeverWritesPlaintextMarker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := SaveJSON(path, testKey(), "test", testRecord{Name: "очень секретное имя", N: 1}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "секретное") {
		t.Fatalf("plaintext leaked onto disk: %s", b)
	}
}

func TestLoadJSONMissingFileIsErrNotExist(t *testing.T) {
	var v testRecord
	err := LoadJSON(filepath.Join(t.TempDir(), "missing.json"), testKey(), "test", &v)
	if !os.IsNotExist(err) {
		t.Fatalf("err = %v, want os.ErrNotExist", err)
	}
}

func TestLoadJSONWrongKeyFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := SaveJSON(path, testKey(), "test", testRecord{Name: "x"}); err != nil {
		t.Fatal(err)
	}
	other := testKey()
	other[0] ^= 1
	var v testRecord
	if err := LoadJSON(path, other, "test", &v); err == nil {
		t.Fatal("want an error decrypting with the wrong key")
	}
}

func TestLoadJSONRejectsPlainJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte(`{"name":"x","n":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var v testRecord
	if err := LoadJSON(path, testKey(), "test", &v); err == nil {
		t.Fatal("LoadJSON must not silently accept a plaintext file — that's LoadOrMigrateJSON's job")
	}
}

func TestLoadOrMigrateJSONMigratesLegacyPlaintext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	backup := filepath.Join(dir, ".encrypted-backup-2026-11-28")
	plain, _ := json.Marshal(testRecord{Name: "мои личные данные", N: 7})
	if err := os.WriteFile(path, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	key := testKey()

	var v testRecord
	migrated, err := LoadOrMigrateJSON(path, key, "test", backup, &v)
	if err != nil {
		t.Fatal(err)
	}
	if !migrated {
		t.Fatal("want migrated=true")
	}
	if v != (testRecord{Name: "мои личные данные", N: 7}) {
		t.Fatalf("got %+v", v)
	}

	// On disk: path is now the encrypted envelope, no plaintext trace.
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "личные") {
		t.Fatalf("plaintext still on disk at path: %s", onDisk)
	}

	// The encrypted backup decrypts to the original plaintext —
	// required so the migration is provably non-destructive.
	backupRaw, err := os.ReadFile(filepath.Join(backup, "state.json.enc"))
	if err != nil || bytes.Contains(backupRaw, plain) {
		t.Fatal("backup contains plaintext or cannot be read")
	}
	backupBytes, err := LoadBytes(filepath.Join(backup, "state.json.enc"), key, "backup/test")
	if err != nil {
		t.Fatal(err)
	}
	if string(backupBytes) != string(plain) {
		t.Fatalf("backup copy does not match original plaintext")
	}

	// A normal LoadJSON on the now-encrypted path works.
	var reloaded testRecord
	if err := LoadJSON(path, key, "test", &reloaded); err != nil {
		t.Fatal(err)
	}
	if reloaded != v {
		t.Fatalf("reloaded = %+v, want %+v", reloaded, v)
	}
}

func TestLoadOrMigrateJSONIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	backup := filepath.Join(dir, ".encrypted-backup-2026-11-28")
	plain, _ := json.Marshal(testRecord{Name: "x", N: 1})
	if err := os.WriteFile(path, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	key := testKey()

	var v1 testRecord
	if migrated, err := LoadOrMigrateJSON(path, key, "test", backup, &v1); err != nil || !migrated {
		t.Fatalf("first migration: migrated=%v err=%v", migrated, err)
	}
	encryptedBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// A second run (service restart) must not re-migrate or alter the file.
	var v2 testRecord
	migrated, err := LoadOrMigrateJSON(path, key, "test", backup, &v2)
	if err != nil {
		t.Fatal(err)
	}
	if migrated {
		t.Fatal("second run must not report migrated=true — already encrypted")
	}
	if v2 != v1 {
		t.Fatalf("v2 = %+v, want %+v", v2, v1)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(encryptedBytes) {
		t.Fatal("re-running migration changed the already-encrypted file on disk")
	}
}

func TestLoadOrMigrateJSONMissingFileIsNoop(t *testing.T) {
	dir := t.TempDir()
	var v testRecord
	migrated, err := LoadOrMigrateJSON(filepath.Join(dir, "missing.json"), testKey(), "test", filepath.Join(dir, "backup"), &v)
	if err != nil || migrated {
		t.Fatalf("migrated=%v err=%v, want false/nil", migrated, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backup")); !os.IsNotExist(err) {
		t.Fatal("must not create a backup dir when there is nothing to migrate")
	}
}

func TestLoadOrMigrateJSONCorruptFileErrorsWithoutTouchingDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	backup := filepath.Join(dir, "backup")
	corrupt := []byte("{not valid json at all")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	var v testRecord
	migrated, err := LoadOrMigrateJSON(path, testKey(), "test", backup, &v)
	if err == nil {
		t.Fatal("want an error for a corrupt file")
	}
	if migrated {
		t.Fatal("must not report migrated=true on failure")
	}
	onDisk, rerr := os.ReadFile(path)
	if rerr != nil || string(onDisk) != string(corrupt) {
		t.Fatalf("corrupt file must be left untouched: %v / %q", rerr, onDisk)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("must not create a backup for a file that was never validated")
	}
}

func TestSaveLoadBytesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.enc")
	key := testKey()
	data := []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3} // not real JPEG, just binary content
	if err := SaveBytes(path, key, "test", data); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBytes(path, key, "test")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("got %v, want %v", got, data)
	}
}

func TestLoadOrMigrateBytesMigratesLegacyBinary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.jpg")
	backup := filepath.Join(dir, "backup")
	data := []byte{0xff, 0xd8, 0xff, 0xe0, 9, 9, 9}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	key := testKey()
	validateAny := func([]byte) bool { return true }
	got, migrated, err := LoadOrMigrateBytes(path, key, "test", backup, validateAny)
	if err != nil || !migrated {
		t.Fatalf("migrated=%v err=%v", migrated, err)
	}
	if string(got) != string(data) {
		t.Fatalf("got %v, want %v", got, data)
	}
	reread, err := LoadBytes(path, key, "test")
	if err != nil || string(reread) != string(data) {
		t.Fatalf("reread=%v err=%v", reread, err)
	}
}

func TestRequireKey(t *testing.T) {
	if err := RequireKey(testKey(), "state.json"); err != nil {
		t.Fatal(err)
	}
	if err := RequireKey(nil, "state.json"); err == nil || !strings.Contains(err.Error(), "state.json") {
		t.Fatalf("err = %v, want a state.json-naming error", err)
	}
	if err := RequireKey(make([]byte, 16), "state.json"); err == nil {
		t.Fatal("want an error for a wrong-length key")
	}
}

func TestPreEncryptBackupDirIsOneSharedDatedDir(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	got := PreEncryptBackupDir("/data", now)
	if got != "/data/.encrypted-backup-2026-11-28" {
		t.Fatalf("got %q", got)
	}
	// Same day, different moment → same directory, so every store migrated
	// that day lands in one shared backup folder.
	later := now.Add(5 * time.Hour)
	if PreEncryptBackupDir("/data", later) != got {
		t.Fatal("same UTC day must produce the same backup dir")
	}
}

func TestMigrateFileMigratesWithoutReturningPlaintext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.bin")
	backup := filepath.Join(dir, "backup")
	data := []byte{1, 2, 3, 4}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	key := testKey()
	migrated, err := MigrateFile(path, key, "test", backup, func([]byte) bool { return true })
	if err != nil || !migrated {
		t.Fatalf("migrated=%v err=%v", migrated, err)
	}
	got, err := LoadBytes(path, key, "test")
	if err != nil || string(got) != string(data) {
		t.Fatalf("got=%v err=%v", got, err)
	}

	// Second call: already encrypted, not migrated again.
	migrated, err = MigrateFile(path, key, "test", backup, func([]byte) bool { return true })
	if err != nil || migrated {
		t.Fatalf("second call: migrated=%v err=%v, want false/nil", migrated, err)
	}
}

func TestMigrationBackupsPreservePathsAndExistingFiles(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, ".encrypted-backup-2026-11-28")
	for _, name := range []string{"one/item.json", "two/item.json"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		data := []byte(`{"source":"` + name + `"}`)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, migrated, err := LoadOrMigrateBytes(path, testKey(), "test", backup, json.Valid); err != nil || !migrated {
			t.Fatalf("%s: migrated=%v err=%v", name, migrated, err)
		}
		got, err := LoadBytes(filepath.Join(backup, name+".enc"), testKey(), "backup/test")
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("backup %s: %q, %v", name, got, err)
		}
	}
	path := filepath.Join(dir, "one/item.json")
	replacement := []byte(`{"new":true}`)
	if err := os.WriteFile(path, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	if _, migrated, err := LoadOrMigrateBytes(path, testKey(), "test", backup, json.Valid); err == nil || migrated {
		t.Fatalf("existing backup must prevent migration: migrated=%v err=%v", migrated, err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, replacement) {
		t.Fatal("plaintext changed on backup conflict")
	}
	got, _ = LoadBytes(filepath.Join(backup, "one/item.json.enc"), testKey(), "backup/test")
	if string(got) != `{"source":"one/item.json"}` {
		t.Fatal("existing backup changed")
	}
}

func TestMigrationReusesMatchingBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	backup := filepath.Join(dir, "backup")
	data := []byte(`{"ok":true}`)
	if err := os.MkdirAll(backup, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveBytes(filepath.Join(backup, "state.json.enc"), testKey(), "backup/test", data); err != nil {
		t.Fatal(err)
	}
	if _, migrated, err := LoadOrMigrateBytes(path, testKey(), "test", backup, json.Valid); err != nil || !migrated {
		t.Fatalf("migrated=%v err=%v", migrated, err)
	}
}

func TestMigrationRelativeDataPath(t *testing.T) {
	dir := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relDir, err := filepath.Rel(cwd, dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(relDir, "nested", "state.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"ok":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(relDir, "backup")
	if _, migrated, err := LoadOrMigrateBytes(path, testKey(), "test", backup, json.Valid); err != nil || !migrated {
		t.Fatalf("migrated=%v err=%v", migrated, err)
	}
	if _, err := os.Stat(filepath.Join(backup, "nested", "state.json.enc")); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationRejectsDamagedEnvelope(t *testing.T) {
	for _, raw := range []string{`{"version":2,"ciphertext":"x"}`, `{"version":1,"ciphertext":""}`, `{"version":1,"ciphertext":`} {
		t.Run(raw, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "data.json")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			_, migrated, err := LoadOrMigrateBytes(path, testKey(), "test", filepath.Join(dir, "backup"), func([]byte) bool { return true })
			if err == nil || migrated {
				t.Fatalf("expected rejection, got migrated=%v err=%v", migrated, err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != raw {
				t.Fatalf("original changed: %q, %v", got, err)
			}
		})
	}
}

func TestFileContextIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := SaveBytes(path, testKey(), "first", []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBytes(path, testKey(), "second"); err == nil {
		t.Fatal("wrong context accepted")
	}
}

func TestLegacyEnvelopeReadThenSaveUsesV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	legacy, err := Encrypt(testKey(), []byte(`{"name":"legacy","n":7}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(EncryptedFile{Version: 1, Ciphertext: legacy})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	var value testRecord
	if _, err := LoadOrMigrateJSON(path, testKey(), "test", filepath.Join(filepath.Dir(path), "backup"), &value); err != nil {
		t.Fatal(err)
	}
	if value.Name != "legacy" || value.N != 7 {
		t.Fatalf("unexpected legacy content: %+v", value)
	}
	if err := SaveJSON(path, testKey(), "test", value); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var env EncryptedFile
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	if env.Version != 1 || !strings.HasPrefix(env.Ciphertext, "ziz2:") {
		t.Fatal("new save did not preserve envelope and write v2 ciphertext")
	}
}

func TestLegacyPlaintextBackupIsPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	backup := filepath.Join(dir, "backup")
	old := []byte(`{"old":true}`)
	current := []byte(`{"current":true}`)
	if err := os.MkdirAll(backup, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "data.json"), old, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, current, 0600); err != nil {
		t.Fatal(err)
	}
	if _, migrated, err := LoadOrMigrateBytes(path, testKey(), "test", backup, json.Valid); err != nil || !migrated {
		t.Fatalf("migrate: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(backup, "data.json"))
	if err != nil || !bytes.Equal(saved, old) {
		t.Fatal("existing plaintext backup changed")
	}
	restored, err := LoadBytes(filepath.Join(backup, "data.json.enc"), testKey(), "backup/test")
	if err != nil || !bytes.Equal(restored, current) {
		t.Fatal("encrypted backup differs")
	}
}
