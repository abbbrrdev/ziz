package app

import (
	"fmt"
	"io"
	"log/slog"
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

func prepareEncryptSnapshot() error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	create := !strings.EqualFold(strings.TrimSpace(os.Getenv("ZIZ_ENCRYPT_SNAPSHOT")), "off")
	return snapshotDataNamed(cfg.DataDir, time.Now(), snapshotName(time.Now(), os.Getenv("ZIZ_TZ")), create)
}

func snapshotName(now time.Time, tz string) string {
	loc := time.UTC
	if tz != "" {
		if loaded, err := time.LoadLocation(tz); err == nil {
			loc = loaded
		}
	}
	return "pre-encrypt-" + now.In(loc).Format("2006-01-02")
}

func snapshotData(dataDir string, now time.Time) error {
	return snapshotDataNamed(dataDir, now, snapshotName(now, "UTC"), true)
}
func snapshotDataInLocation(dataDir string, now time.Time, location *time.Location) error {
	tz := "UTC"
	if location != nil {
		tz = location.String()
	}
	return snapshotDataNamed(dataDir, now, snapshotName(now, tz), true)
}
func snapshotDataWithMode(dataDir string, now time.Time, create bool) error {
	return snapshotDataNamed(dataDir, now, snapshotName(now, "UTC"), create)
}

func snapshotDataNamed(dataDir string, now time.Time, name string, create bool) error {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("снимок data: не удалось создать %s; проверьте права и место: %w", dataDir, err)
	}
	lock := filepath.Join(dataDir, ".encrypt-snapshot.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("снимок data: блокировка %s; проверьте старый lock: %w", lock, err)
	}
	defer os.Remove(lock)
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return fmt.Errorf("снимок data: не удалось прочитать %s: %w", dataDir, err)
	}
	for _, e := range entries {
		if isSnapshotName(e.Name()) && e.IsDir() {
			return moveLegacyFiles(dataDir, filepath.Join(dataDir, e.Name()))
		}
	}
	if !create {
		return checkLegacyWithoutSnapshot(dataDir)
	}
	tmp, err := os.MkdirTemp(dataDir, ".encrypt-snapshot-tmp-")
	if err != nil {
		return fmt.Errorf("снимок data: временный каталог %s: %w", dataDir, err)
	}
	defer os.RemoveAll(tmp)
	if err := copySnapshotTree(dataDir, tmp, true); err != nil {
		return fmt.Errorf("снимок data: копирование не удалось; исправьте путь из ошибки и повторите запуск: %w", err)
	}
	dest := filepath.Join(dataDir, name)
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("снимок data: %s уже существует, проверьте полный снимок", dest)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("снимок data: проверить %s: %w", dest, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return fmt.Errorf("снимок data: публикация %s; проверьте права и свободное место: %w", dest, err)
	}
	return moveLegacyFiles(dataDir, dest)
}

func copySnapshotTree(src, dst string, root bool) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if root && (strings.HasPrefix(name, "pre-encrypt-") || strings.HasPrefix(name, ".encrypt-snapshot-tmp-") || name == ".encrypt-snapshot.lock") {
			continue
		}
		from, to := filepath.Join(src, name), filepath.Join(dst, name)
		info, err := os.Lstat(from)
		if err != nil {
			return snapshotPathError(from, err)
		}
		if isBrowserSingleton(from) {
			continue
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(from)
			if err != nil {
				return snapshotPathError(from, err)
			}
			if err = os.Symlink(target, to); err != nil {
				return snapshotPathError(from, err)
			}
		case info.IsDir():
			if err = os.Mkdir(to, 0700); err != nil {
				return snapshotPathError(from, err)
			}
			if err = copySnapshotTree(from, to, false); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err = copySnapshotFile(from, to); err != nil {
				return snapshotPathError(from, err)
			}
		case skipSnapshotType(from, info.Mode()):
			continue
		default:
			return fmt.Errorf("снимок data: неподдерживаемый тип %s (%s): %s", snapshotFileType(info.Mode()), info.Mode(), from)
		}
	}
	return nil
}
func isBrowserSingleton(path string) bool {
	return strings.HasPrefix(filepath.Base(path), "Singleton") && strings.Contains(filepath.Clean(path), string(filepath.Separator)+"browser"+string(filepath.Separator))
}
func skipSnapshotType(path string, mode os.FileMode) bool {
	if mode&os.ModeSocket != 0 || mode&os.ModeNamedPipe != 0 || mode&os.ModeDevice != 0 {
		slog.Warn("снимок data: пропущен специальный файл", "path", path, "type", snapshotFileType(mode))
		return true
	}
	return false
}
func snapshotFileType(mode os.FileMode) string {
	switch {
	case mode&os.ModeSocket != 0:
		return "socket"
	case mode&os.ModeNamedPipe != 0:
		return "FIFO"
	case mode&os.ModeDevice != 0:
		return "device"
	}
	return "unknown"
}
func snapshotPathError(path string, err error) error {
	return fmt.Errorf("снимок data: путь %s; проверьте файл и место, затем повторите: %w", path, err)
}
func isSnapshotName(name string) bool {
	if !strings.HasPrefix(name, "pre-encrypt-") || len(name) != len("pre-encrypt-")+10 {
		return false
	}
	_, err := time.Parse("2006-01-02", strings.TrimPrefix(name, "pre-encrypt-"))
	return err == nil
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
