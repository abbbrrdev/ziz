package sites

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// saveLocked encrypts value and atomically writes it through the
// injectable writeFile/rename, same as every other Store write.
func (s *Store) saveLocked(value disk) error {
	plain, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	ciphertext, err := crypt.Encrypt(s.key, plain)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(crypt.EncryptedFile{Version: 1, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := s.writeFile(tmp, b, 0o600); err != nil {
		return err
	}
	return s.rename(tmp, s.path)
}

// loadFromBytesLocked decrypts b into s.disk — or, if b is a legacy
// plaintext sites.json (not yet our encrypted envelope), migrates it in
// place: a backup copy goes to data/.pre-encrypt-<date>/ first, then
// saveLocked writes the encrypted replacement through the same injectable
// writeFile/rename Store already uses, so the one existing fault-injection
// test (disk full) still exercises the real write path.
//
// corruptErr is a JSON-shape failure Open treats as "corrupt, isolate and
// start empty" (its pre-existing policy); hardErr is anything else
// (decrypt failure, backup/write failure) that Open must not paper over.
func (s *Store) loadFromBytesLocked(b []byte, dataDir string) (corruptErr, hardErr error) {
	var env crypt.EncryptedFile
	if json.Unmarshal(b, &env) == nil && env.Version == 1 && env.Ciphertext != "" {
		plain, err := crypt.Decrypt(s.key, env.Ciphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt sites.json: %w", err)
		}
		if err := json.Unmarshal(plain, &s.disk); err != nil {
			return err, nil
		}
		return nil, nil
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return err, nil
	}
	backupDir := crypt.PreEncryptBackupDir(dataDir, time.Now())
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return nil, fmt.Errorf("backup dir for migrating sites.json: %w", err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "sites.json"), b, 0o600); err != nil {
		return nil, fmt.Errorf("backup sites.json before encrypting: %w", err)
	}
	if err := s.saveLocked(s.disk); err != nil {
		return nil, fmt.Errorf("write migrated sites.json: %w", err)
	}
	return nil, nil
}
