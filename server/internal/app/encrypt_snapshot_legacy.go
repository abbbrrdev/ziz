package app

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// moveLegacyFiles runs only after the complete snapshot has been published.
// Linking first gives exclusive destination creation and preserves the source if
// interrupted. A retry can finish unlinking a source already linked to its target.
func moveLegacyFiles(dataDir, snapshot string) error {
	count := 0
	var legacyDirs []string
	err := filepath.WalkDir(dataDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == dataDir {
			return nil
		}
		insideLegacy := false
		for _, dir := range legacyDirs {
			if strings.HasPrefix(path, dir+string(filepath.Separator)) {
				insideLegacy = true
				break
			}
		}
		if entry.IsDir() {
			if filepath.Dir(path) == dataDir && (strings.HasPrefix(entry.Name(), "pre-encrypt-") || strings.HasPrefix(entry.Name(), ".encrypt-snapshot")) {
				return filepath.SkipDir
			}
			if insideLegacy || strings.HasPrefix(entry.Name(), ".pre-encrypt-") {
				rel, err := filepath.Rel(dataDir, path)
				if err != nil {
					return err
				}
				if err := legacyMkdir(snapshot, filepath.Join(snapshot, "legacy", rel)); err != nil {
					return err
				}
				legacyDirs = append(legacyDirs, path)
			}
			return nil
		}
		name := entry.Name()
		if !insideLegacy && !strings.HasPrefix(name, ".pre-encrypt-") && !strings.Contains(name, ".corrupt-") {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("неподдерживаемый тип legacy-файла %s", path)
		}
		rel, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(snapshot, "legacy", rel)
		if err := legacyMkdir(snapshot, filepath.Dir(dst)); err != nil {
			return err
		}
		if err := os.Link(path, dst); err != nil {
			if !os.IsExist(err) {
				return err
			}
			existing, statErr := os.Lstat(dst)
			if statErr != nil {
				return statErr
			}
			if !existing.Mode().IsRegular() || !os.SameFile(info, existing) {
				return fmt.Errorf("legacy-файл уже существует: %s", dst)
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		count++
		return nil
	})
	if err == nil {
		for i := len(legacyDirs) - 1; i >= 0; i-- {
			if removeErr := os.Remove(legacyDirs[i]); removeErr != nil {
				err = removeErr
				break
			}
		}
	}
	slog.Info("перенос legacy-файлов в снимок", "count", count)
	if err != nil {
		return fmt.Errorf("снимок data: перенос legacy-файлов: %w", err)
	}
	return nil
}

// Check every component without following symlinks, including an existing legacy directory.
func legacyMkdir(snapshot, dir string) error {
	rel, err := filepath.Rel(snapshot, dir)
	if err != nil {
		return err
	}
	current := snapshot
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("не каталог legacy: %s", current)
		}
	}
	return nil
}

func checkLegacyWithoutSnapshot(dataDir string) error {
	return filepath.WalkDir(dataDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".pre-encrypt-") {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".pre-encrypt-") || strings.Contains(entry.Name(), ".corrupt-") {
			return fmt.Errorf("снимок data: найден legacy-файл, но полный снимок отсутствует; включите ZIZ_ENCRYPT_SNAPSHOT")
		}
		return nil
	})
}
