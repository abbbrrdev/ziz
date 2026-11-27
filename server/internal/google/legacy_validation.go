package google

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/rauan/ziz/internal/crypt"
)

func validateLegacyStore(path string, key []byte) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if crypt.LooksLikeEncryptedFile(b) {
		return nil
	}
	var rows map[string]string
	if err := json.Unmarshal(b, &rows); err != nil {
		return err
	}
	for _, value := range rows {
		pt, err := crypt.DecryptContext(key, "google", value)
		if err != nil {
			return fmt.Errorf("google legacy token: %w", err)
		}
		var token Token
		if err := json.Unmarshal(pt, &token); err != nil {
			return fmt.Errorf("google legacy token: %w", err)
		}
	}
	return nil
}
