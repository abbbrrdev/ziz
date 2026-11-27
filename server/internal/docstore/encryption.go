package docstore

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// loadFromBytesLocked decrypts b into s.disk — or, if b is a legacy
// plaintext docs.json (not yet our encrypted envelope), migrates it in
// place: a backup copy goes to data/.pre-encrypt-<date>/ first, then
// saveLocked writes the encrypted replacement.
//
// corruptErr is a JSON-shape failure Open treats as "corrupt, isolate and
// start empty" (its pre-existing policy, see Open); hardErr is anything
// else (decrypt failure, backup/write failure) that Open must not paper over.
func (s *Store) loadFromBytesLocked(b []byte, dataDir string) (corruptErr, hardErr error) {
	var env crypt.EncryptedFile
	if json.Unmarshal(b, &env) == nil && env.Version == 1 && env.Ciphertext != "" {
		plain, err := crypt.DecryptContext(s.key, "docstore-index", env.Ciphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt docs.json: %w", err)
		}
		if err := json.Unmarshal(plain, &s.disk); err != nil {
			return err, nil
		}
		return nil, nil
	}
	if crypt.LooksLikeEncryptedFile(b) {
		return nil, fmt.Errorf("docstore: damaged or unsupported encrypted envelope")
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return err, nil
	}
	backupDir := crypt.PreEncryptBackupDir(dataDir, time.Now())
	if _, err := crypt.MigrateFile(s.path, s.key, "docstore-index", backupDir, json.Valid); err != nil {
		return nil, fmt.Errorf("migrate docs.json: %w", err)
	}
	return nil, nil
}

// migrateBlobsLocked encrypts every known document's spec.json and rendered
// file that is still legacy plaintext. Called once at Open, after docs.json
// itself is loaded — s.disk.Docs is the only source of valid document ids,
// so this never has to list directories or guess at content. Errors must
// stop Open so unreadable encrypted data is never silently ignored.
func (s *Store) migrateBlobsLocked() error {
	backupDir := crypt.PreEncryptBackupDir(s.dir, time.Now())
	alwaysValid := func([]byte) bool { return true }
	for _, d := range s.disk.Docs {
		if _, err := crypt.MigrateFile(s.specPath(d.ID), s.key, "docstore-spec", backupDir, json.Valid); err != nil {
			return fmt.Errorf("docstore: migrate spec %s: %w", d.ID, err)
		}
		if _, err := crypt.MigrateFile(s.filePath(d.ID, d.Kind), s.key, "docstore-file", backupDir, alwaysValid); err != nil {
			return fmt.Errorf("docstore: migrate file %s: %w", d.ID, err)
		}
	}
	return nil
}
