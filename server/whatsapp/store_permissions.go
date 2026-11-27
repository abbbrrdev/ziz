package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// prepareWhatsAppStore restricts existing files before SQLite opens them. SQLite
// creates journal/WAL files using the database file's permissions.
func prepareWhatsAppStore(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "whatsapp.db")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Chmod(path+suffix, 0o600); err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("restrict sqlite sidecar: %w", err)
		}
	}
	return path, nil
}
