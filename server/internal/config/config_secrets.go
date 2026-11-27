// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/crypt"
)

func loadPublicURLAndSecret(c *Config) error {
	var err error
	c.PublicAddr = get("ZIZ_PUBLIC_ADDR", "127.0.0.1:8790")
	c.TunnelAddr = get("ZIZ_TUNNEL_ADDR", "127.0.0.1:8791")
	c.TrustedProxies = get("ZIZ_TRUSTED_PROXIES", "")
	c.PublicURL = strings.TrimRight(get("ZIZ_PUBLIC_URL", ""), "/")
	if (c.Sites || c.RecipeGallery || c.Helpers) && c.PublicURL == "" {
		return errors.New("ZIZ_SITES, ZIZ_RECIPE_GALLERY или ZIZ_HELPERS включён, но нет ZIZ_PUBLIC_URL (нужна публичная ссылка)")
	}
	if c.PrivacyURL == "" {
		if c.PublicURL != "" {
			c.PrivacyURL = c.PublicURL + "/privacy"
		} else {
			// No public host configured at all (local dev/CLI) — there is
			// nothing to build a full URL from. The bare path is only ever
			// relayed to a real messenger when ZIZ_PUBLIC_URL is also set,
			// so this fallback never reaches a chat as a bot command.
			c.PrivacyURL = "/privacy"
		}
	}

	secretKeyRaw, err := resolveSecret(os.Getenv("ZIZ_SECRET_KEY"))
	if err != nil {
		return fmt.Errorf("ZIZ_SECRET_KEY: %w", err)
	}
	if c.SecretKey, err = crypt.ParseKey(secretKeyRaw); err != nil {
		return fmt.Errorf("ZIZ_SECRET_KEY: %w (сгенерируй: openssl rand -base64 32)", err)
	}
	// Unconditional since задача 54 (docs/security-audit-2026-11.md №12):
	// state.json and every other personal-data store now require the key
	// to even start — see internal/store, internal/task, internal/calendar
	// and friends. Never suggest generating a NEW key here: if the service
	// already ran, a fresh key cannot decrypt data already encrypted under
	// the old one (business/connector/google/grouphistory/memory/mobileapi/
	// platonus, now also state/calendar/tasks/docs/sites/communities/
	// boardgames/pending/actions).
	if len(c.SecretKey) == 0 {
		return errors.New("ZIZ_SECRET_KEY не задан — нужен постоянный ключ (32 байта, base64) для шифрования личных данных на диске. " +
			"Если сервис уже работал — используй СУЩЕСТВУЮЩИЙ ключ, не генерируй новый: новый ключ не расшифрует уже сохранённые данные. " +
			"Для первой установки сгенерируй один раз (openssl rand -base64 32) и сохрани отдельно от сервера.")
	}
	if c.PreEncryptRetentionDays, err = strconv.Atoi(get("ZIZ_PRE_ENCRYPT_RETENTION_DAYS", "0")); err != nil || c.PreEncryptRetentionDays < 0 {
		return errors.New("ZIZ_PRE_ENCRYPT_RETENTION_DAYS must be a non-negative integer (0 disables cleanup)")
	}
	if _, err := CallRecordingRetention(); err != nil {
		return err
	}
	if _, err := ExportRetention(); err != nil {
		return err
	}
	if c.Memory && c.MemoryEmbeddings == "openai" && c.OpenAIKey == "" {
		return errors.New("ZIZ_MEMORY_EMBEDDINGS=openai требует OPENAI_API_KEY")
	}
	return nil
}
