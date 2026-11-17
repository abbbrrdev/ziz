package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

// DiscardProfile makes Close erase a persistent encrypted browser profile
// rather than saving it. It is used only for a person's full data erasure.
func (s *Session) DiscardProfile() {
	s.profileMu.Lock()
	s.discardProfile = true
	s.profileMu.Unlock()
}

// ForgetProfile removes a closed browser profile by its opaque owner hash.
func ForgetProfile(dataDir, owner string) error {
	if owner == "" {
		return nil
	}
	hash := sha256.Sum256([]byte(owner))
	base := filepath.Join(dataDir, "browser")
	name := hex.EncodeToString(hash[:])
	if err := os.RemoveAll(filepath.Join(base, name)); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(base, name+".profile.enc")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
