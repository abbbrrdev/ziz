// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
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
	if c.GroupCatchup && len(c.SecretKey) == 0 {
		return errors.New("ZIZ_GROUP_CATCHUP=on требует ZIZ_SECRET_KEY для шифрования истории")
	}
	if c.Memory && len(c.SecretKey) == 0 {
		return errors.New("ZIZ_MEMORY=on требует ZIZ_SECRET_KEY для шифрования личной памяти")
	}
	if c.Platonus && len(c.SecretKey) == 0 {
		return errors.New("ZIZ_PLATONUS=on требует ZIZ_SECRET_KEY для шифрования пароля")
	}
	if c.Memory && c.MemoryEmbeddings == "openai" && c.OpenAIKey == "" {
		return errors.New("ZIZ_MEMORY_EMBEDDINGS=openai требует OPENAI_API_KEY")
	}
	return nil
}
