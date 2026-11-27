package sites

import (
	"encoding/json"
	"fmt"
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
	ciphertext, err := crypt.EncryptContext(s.key, "sites", plain)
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

// loadFromBytesLocked decrypts b or migrates a legacy plaintext sites.json
// using the shared verified backup and migration helper.
//
// corruptErr is a JSON-shape failure Open treats as "corrupt, isolate and
// start empty" (its pre-existing policy); hardErr is anything else
// (decrypt failure, backup/write failure) that Open must not paper over.
func (s *Store) loadFromBytesLocked(b []byte, dataDir string) (corruptErr, hardErr error) {
	var env crypt.EncryptedFile
	if json.Unmarshal(b, &env) == nil && env.Version == 1 && env.Ciphertext != "" {
		plain, err := crypt.DecryptContext(s.key, "sites", env.Ciphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt sites.json: %w", err)
		}
		if err := json.Unmarshal(plain, &s.disk); err != nil {
			return err, nil
		}
		return nil, nil
	}
	if crypt.LooksLikeEncryptedFile(b) {
		return nil, fmt.Errorf("sites: damaged or unsupported encrypted envelope")
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return err, nil
	}
	backupDir := crypt.PreEncryptBackupDir(dataDir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "sites", backupDir, &s.disk); err != nil {
		return nil, fmt.Errorf("migrate sites.json: %w", err)
	}
	return nil, nil
}
