package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/rauan/ziz/internal/heroes"
)

// deleteHeroData also works after heroes or the entire mobile API was disabled.
func (a *app) deleteHeroData(owner string) (int, error) {
	if a.mobile != nil && a.mobile.heroes != nil {
		return a.mobile.heroes.DeleteOwner(owner)
	}
	path := filepath.Join(a.cfg.DataDir, "mobile", "heroes.json.enc")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	store, err := heroes.OpenStore(a.cfg.DataDir, a.cfg.SecretKey)
	if err != nil {
		return 0, err
	}
	return store.DeleteOwner(owner)
}
