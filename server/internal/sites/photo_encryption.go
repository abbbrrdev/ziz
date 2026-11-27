package sites

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const sitePhotoContext = "sites-photo"

// migratePhotos protects pending and unpublished photos as well as public ones.
func (s *Store) migratePhotos(dataDir string) error {
	backup := crypt.PreEncryptBackupDir(dataDir, time.Now())
	err := filepath.WalkDir(s.mediaDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("sites photo: symbolic link: %s", path)
		}
		if strings.ToLower(filepath.Ext(path)) != ".jpg" {
			return nil
		}
		_, err = crypt.MigrateFile(path, s.key, sitePhotoContext, backup, func(b []byte) bool { return bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}) })
		return err
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
