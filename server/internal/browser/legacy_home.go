package browser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var legacyHomeInUse = chromeUsesLegacyHome

func cleanupLegacyHome(base string) error {
	home := filepath.Join(base, "home")
	_, err := os.Lstat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	inUse, err := legacyHomeInUse(home)
	if err != nil {
		return fmt.Errorf("browser: cannot verify legacy home is unused: %w", err)
	}
	if inUse {
		return errors.New("browser: legacy home is used by Chromium; stop the old process before startup")
	}
	if err := os.RemoveAll(home); err != nil {
		return fmt.Errorf("browser: remove legacy home: %w", err)
	}
	return nil
}
