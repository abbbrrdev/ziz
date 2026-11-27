package platonus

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
	var rows []Credential
	if err := json.Unmarshal(b, &rows); err != nil {
		return err
	}
	for _, row := range rows {
		if row.Password != "" {
			if _, err := crypt.DecryptContext(key, "platonus", row.Password); err != nil {
				return fmt.Errorf("platonus legacy password: %w", err)
			}
		}
	}
	return nil
}
