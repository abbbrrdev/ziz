package mobileapi

import (
	"os"
	"path/filepath"
	"strings"
)

// readAllFilesContaining concatenates every regular file under dir — used by
// tests asserting that no plaintext sensitive content ever hits disk.
func readAllFilesContaining(dir string) ([]byte, error) {
	var all []byte
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		all = append(all, b...)
		return nil
	})
	return all, err
}

func contains(b []byte, s string) bool { return strings.Contains(string(b), s) }
