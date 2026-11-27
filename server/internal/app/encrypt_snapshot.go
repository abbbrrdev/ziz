package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/config"
)

func prepareCommandSnapshot(cmd string) error {
	switch cmd {
	case "serve", "chat", "doctor", "send", "call", "device", "usage":
		return prepareEncryptSnapshot()
	}
	return nil
}

// prepareEncryptSnapshot runs before any command that can open a data store.
func prepareEncryptSnapshot() error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ZIZ_ENCRYPT_SNAPSHOT")), "off") {
		return snapshotDataWithMode(cfg.DataDir, time.Now(), false)
	}
	return snapshotData(cfg.DataDir, time.Now())
}

func snapshotData(dataDir string, now time.Time) error {
	return snapshotDataWithMode(dataDir, now, true)
}

func snapshotDataWithMode(dataDir string, now time.Time, create bool) error {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("снимок data: создать каталог: %w", err)
	}
	// Lock prevents concurrent processes from publishing two different snapshots.
	lock := filepath.Join(dataDir, ".encrypt-snapshot.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("снимок data: невозможно получить блокировку %s: %w", lock, err)
	}
	defer os.Remove(lock)
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return fmt.Errorf("снимок data: прочитать каталог: %w", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "pre-encrypt-") && entry.IsDir() {
			return moveLegacyFiles(dataDir, filepath.Join(dataDir, entry.Name()))
		}
	}
	if !create {
		return checkLegacyWithoutSnapshot(dataDir)
	}
	tmp, err := os.MkdirTemp(dataDir, ".encrypt-snapshot-tmp-")
	if err != nil {
		return fmt.Errorf("снимок data: создать временный каталог: %w", err)
	}
	defer os.RemoveAll(tmp)
	if err := copySnapshotTree(dataDir, tmp, true); err != nil {
		return fmt.Errorf("снимок data: копирование не удалось (проверьте свободное место и права): %w", err)
	}
	dest := filepath.Join(dataDir, "pre-encrypt-"+now.UTC().Format("2006-01-02"))
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("снимок data: путь %s уже существует", dest)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("снимок data: проверить путь: %w", err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return fmt.Errorf("снимок data: опубликовать снимок: %w", err)
	}
	return moveLegacyFiles(dataDir, dest)
}

func copySnapshotTree(src, dst string, root bool) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if root && (strings.HasPrefix(name, "pre-encrypt-") || strings.HasPrefix(name, ".encrypt-snapshot-tmp-") || name == ".encrypt-snapshot.lock") {
			continue
		}
		from, to := filepath.Join(src, name), filepath.Join(dst, name)
		info, err := os.Lstat(from)
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			if err := os.Mkdir(to, 0700); err != nil {
				return err
			}
			if err := copySnapshotTree(from, to, false); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copySnapshotFile(from, to); err != nil {
				return err
			}
		default:
			return fmt.Errorf("неподдерживаемый тип файла %s", from)
		}
	}
	return nil
}

func copySnapshotFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
