package connector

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
	var rows []Connector
	if err := json.Unmarshal(b, &rows); err != nil {
		return err
	}
	for _, row := range rows {
		for _, value := range []string{row.Token, row.RefreshToken} {
			if value == "" {
				continue
			}
			if _, err := crypt.DecryptContext(key, "connector", value); err != nil {
				return fmt.Errorf("connector legacy token: %w", err)
			}
		}
	}
	return nil
}
