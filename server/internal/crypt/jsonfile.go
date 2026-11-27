package crypt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RequireKey is what every Open/OpenStore constructor in this repo calls
// before touching disk: without ZIZ_SECRET_KEY the service must refuse to
// start, never silently fall back to writing plaintext (находка №12,
// docs/security-audit-2026-11.md). what names the caller's own file for a
// clear error ("state.json needs ZIZ_SECRET_KEY...").
func RequireKey(key []byte, what string) error {
	if len(key) != 32 {
		return fmt.Errorf("%s needs ZIZ_SECRET_KEY (32 bytes, base64) to encrypt data at rest — see docs/security-audit-2026-11.md №12", what)
	}
	return nil
}

// PreEncryptBackupDir is the one shared backup directory every store's
// LoadOrMigrateJSON/LoadOrMigrateBytes call copies its legacy plaintext
// into before encrypting — one dated directory per day, shared across every
// store migrated that day, so a single retention sweep
// (see internal/app's pre-encrypt cleanup) covers all of them.
func PreEncryptBackupDir(dataDir string, now time.Time) string {
	return filepath.Join(dataDir, ".encrypted-backup-"+now.UTC().Format("2006-01-02"))
}

// EncryptedFile is the on-disk envelope every encrypted store in this repo
// uses (the same shape internal/business, internal/memory etc. already
// wrote by hand before this helper existed): Version pins the format,
// Ciphertext is base64(nonce||ciphertext) from Encrypt.
type EncryptedFile struct {
	Version    int    `json:"version"`
	Ciphertext string `json:"ciphertext"`
}

// SaveJSON encrypts v as JSON and atomically writes the envelope to path
// (temp file + rename, same pattern as every unencrypted store already
// uses). 0600 — only the service's own user can read it even without the key.
func SaveJSON(path string, key []byte, context string, v any) error {
	plain, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return SaveBytes(path, key, context, plain)
}

// SaveBytes is SaveJSON for data that is already a byte slice (photos,
// documents) — it skips JSON-marshaling (and the base64 that would add to
// []byte) the payload a second time; the envelope itself still base64s the
// ciphertext once, same as SaveJSON.
func SaveBytes(path string, key []byte, context string, plain []byte) error {
	ciphertext, err := EncryptContext(key, context, plain)
	if err != nil {
		return err
	}
	envelope, err := json.MarshalIndent(EncryptedFile{Version: 1, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, envelope, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadJSON reads path's encrypted envelope and decrypts it into v. A
// missing file returns the underlying os.ErrNotExist (errors.Is works),
// matching os.ReadFile's convention so callers keep their existing
// "no state yet" branch unchanged.
func LoadJSON(path string, key []byte, context string, v any) error {
	plain, err := LoadBytes(path, key, context)
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, v)
}

// LoadBytes is LoadJSON without the final JSON decode — for photos/documents
// stored as raw encrypted bytes.
func LoadBytes(path string, key []byte, context string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	env, ok := parseEnvelope(raw)
	if !ok {
		return nil, fmt.Errorf("%s is not a recognized encrypted file", path)
	}
	plain, err := DecryptContext(key, context, env.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("decrypt %s: %w", path, err)
	}
	return plain, nil
}

func parseEnvelope(raw []byte) (EncryptedFile, bool) {
	var env EncryptedFile
	if json.Unmarshal(raw, &env) != nil || env.Version != 1 || env.Ciphertext == "" {
		return EncryptedFile{}, false
	}
	return env, true
}

// LooksLikeEncryptedFile conservatively identifies even malformed envelopes.
// An ambiguous legacy file is rejected rather than overwritten.
func LooksLikeEncryptedFile(raw []byte) bool {
	return bytes.Contains(raw, []byte(`"ciphertext"`))
}

// LoadOrMigrateJSON loads path into v, transparently migrating a legacy
// plaintext JSON file to the encrypted envelope SaveJSON/LoadJSON use. See
// LoadOrMigrateBytes for the exact migration sequence (copy → encrypt →
// verify → atomic replace) — this is that same sequence with a JSON decode
// on both ends, so v ends up populated either way.
func LoadOrMigrateJSON(path string, key []byte, context string, backupDir string, v any) (migrated bool, err error) {
	plain, migrated, err := LoadOrMigrateBytes(path, key, context, backupDir, json.Valid)
	if err != nil {
		return false, err
	}
	if plain == nil {
		return false, nil // path didn't exist
	}
	if err := json.Unmarshal(plain, v); err != nil {
		return false, fmt.Errorf("parse %s: %w", path, err)
	}
	return migrated, nil
}

// LoadOrMigrateBytes is the primitive behind LoadOrMigrateJSON, usable
// directly for non-JSON payloads (docstore's photo bytes): validate decides
// whether raw bytes that aren't our encrypted envelope look like a genuine
// legacy plaintext file worth migrating (json.Valid for JSON stores; photos
// pass a validator that just checks the bytes are non-empty).
//
// Flow, never destructive until proven safe:
//  1. path doesn't exist → (nil, false, nil).
//  2. path already holds the encrypted envelope → decrypt, done, not migrated.
//  3. Otherwise, validate(raw) must hold — a validation failure means a
//     genuinely corrupt file, reported as an error without touching
//     anything on disk.
//  4. Encrypt a backup into backupDir at its relative path with a .enc suffix
//     (0600, backup context), without overwriting an existing backup; verify it.
//  5. Encrypt raw into path+".migrate.tmp".
//  6. Re-read and decrypt that tmp file; it must reproduce raw byte-for-byte
//     — only then is it renamed over path, replacing the plaintext in one
//     atomic step. Any failure before this point leaves path's plaintext
//     untouched; the backup copy already made in step 4 is left for the
//     caller's retention policy to clean up later.
func LoadOrMigrateBytes(path string, key []byte, context string, backupDir string, validate func([]byte) bool) (plain []byte, migrated bool, err error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if env, ok := parseEnvelope(raw); ok {
		plain, err := DecryptContext(key, context, env.Ciphertext)
		if err != nil {
			return nil, false, fmt.Errorf("decrypt %s: %w", path, err)
		}
		return plain, false, nil
	}
	if LooksLikeEncryptedFile(raw) {
		return nil, false, fmt.Errorf("%s has a damaged or unsupported encrypted envelope", path)
	}
	if !validate(raw) {
		return nil, false, fmt.Errorf("%s is neither a valid encrypted file nor valid plaintext — refusing to touch it", path)
	}
	if err := migrateToEncrypted(path, key, context, backupDir, raw); err != nil {
		return nil, false, err
	}
	return raw, true, nil
}

// MigrateFile is LoadOrMigrateBytes for callers that only need the
// migration side effect, not the plaintext itself — e.g. encrypting many
// existing per-document files at startup without holding each one's full
// content around just to discard it.
func MigrateFile(path string, key []byte, context string, backupDir string, validate func([]byte) bool) (migrated bool, err error) {
	_, migrated, err = LoadOrMigrateBytes(path, key, context, backupDir, validate)
	return migrated, err
}

// migrateToEncrypted implements steps 4–6 of LoadOrMigrateBytes' flow.
func migrateToEncrypted(path string, key []byte, context string, backupDir string, raw []byte) error {
	rel, err := filepath.Rel(filepath.Dir(backupDir), path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("backup %s: path must be inside the data directory", path)
	}
	backupPath := filepath.Join(backupDir, rel) + ".enc"
	backupContext := "backup/" + context
	if err := os.MkdirAll(filepath.Dir(backupPath), 0o700); err != nil {
		return fmt.Errorf("backup dir for migrating %s: %w", path, err)
	}
	backupCiphertext, err := EncryptContext(key, backupContext, raw)
	if err != nil {
		return fmt.Errorf("encrypt backup %s: %w", path, err)
	}
	backupEnvelope, err := json.Marshal(EncryptedFile{Version: 1, Ciphertext: backupCiphertext})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(backupPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, writeErr := f.Write(backupEnvelope)
		if writeErr == nil {
			writeErr = f.Sync()
		}
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			os.Remove(backupPath)
			return fmt.Errorf("backup %s before encrypting: %w", path, errors.Join(writeErr, closeErr))
		}
	} else if !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("backup %s before encrypting: %w", path, err)
	}
	backup, err := os.ReadFile(backupPath)
	if err != nil {
		return fmt.Errorf("verify backup %s: %w", path, err)
	}
	backupEnv, ok := parseEnvelope(backup)
	if !ok {
		return fmt.Errorf("verify backup %s: invalid encrypted envelope", path)
	}
	backupPlain, err := DecryptContext(key, backupContext, backupEnv.Ciphertext)
	if err != nil {
		return fmt.Errorf("verify backup %s: %w", path, err)
	}
	if !bytes.Equal(backupPlain, raw) {
		return fmt.Errorf("verify backup %s: existing backup differs from plaintext", path)
	}
	ciphertext, err := EncryptContext(key, context, raw)
	if err != nil {
		return fmt.Errorf("encrypt %s: %w", path, err)
	}
	envelope, err := json.MarshalIndent(EncryptedFile{Version: 1, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".migrate.tmp"
	if err := os.WriteFile(tmp, envelope, 0o600); err != nil {
		return fmt.Errorf("write migrated %s: %w", path, err)
	}
	verifyRaw, err := os.ReadFile(tmp)
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("verify migrated %s: %w", path, err)
	}
	verifyEnv, ok := parseEnvelope(verifyRaw)
	if !ok {
		os.Remove(tmp)
		return fmt.Errorf("verify migrated %s: wrote an invalid envelope", path)
	}
	verifyPlain, err := DecryptContext(key, context, verifyEnv.Ciphertext)
	if err != nil || !bytes.Equal(verifyPlain, raw) {
		os.Remove(tmp)
		return fmt.Errorf("verify migrated %s: round-trip mismatch, aborting", path)
	}
	return os.Rename(tmp, path)
}
