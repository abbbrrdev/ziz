// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

func defaultLocalNoThink(model string) bool {
	name := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(name, "qwen3") && !strings.Contains(name, "instruct")
}

// Has reports whether a channel is enabled.
func (c *Config) Has(channel string) bool { return slices.Contains(c.Channels, channel) }

// resolveSecret returns the value as is, or reads it from the macOS Keychain
// when written as "keychain:<service>/<account>" — so keys never sit in .env
// in plain text. macOS asks once whether ziz may read the item.
func resolveSecret(v string) (string, error) {
	v = strings.TrimSpace(v)
	ref, ok := strings.CutPrefix(v, "keychain:")
	if !ok {
		return v, nil
	}
	service, account, ok := strings.Cut(ref, "/")
	if !ok || service == "" || account == "" {
		return "", fmt.Errorf("expected keychain:<service>/<account>, got %q", v)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second) // time to click "Allow"
	defer cancel()
	out, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", service, "-a", account, "-w").Output()
	if err != nil {
		return "", fmt.Errorf("read Keychain item %s/%s: %w", service, account, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Allowed reports whether any of the sender's identities is on the allow-list.
// For Telegram pass both "tg:<chat id>" and "@username".
func (c *Config) Allowed(identities ...string) bool {
	if len(c.AllowedHandles) == 0 {
		return true
	}
	for _, id := range identities {
		if id != "" && c.AllowedHandles[NormalizeHandle(id)] {
			return true
		}
	}
	return false
}

// NormalizeHandle canonicalises a sender id:
//
//	"+7 (771) 306-16-16", "87713061616" → "+77713061616"
//	"Ziz.Bot@iCloud.com"                 → "ziz.bot@icloud.com"
//	"@Rauan"                             → "@rauan"   (Telegram username)
//	"tg:123456"                          → "tg:123456" (Telegram chat id)
//	"wa:7701…@s.whatsapp.net"            → unchanged   (WhatsApp chat)
func NormalizeHandle(h string) string {
	h = strings.TrimSpace(h)
	if h == "" || strings.HasPrefix(h, "tg:") || strings.HasPrefix(h, "wa:") || strings.HasPrefix(h, "tgg:") || strings.HasPrefix(h, "wag:") || strings.HasPrefix(h, "img:") {
		return h
	}
	if strings.Contains(h, "@") {
		return strings.ToLower(h)
	}
	var b strings.Builder
	for _, r := range h {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if d == "" {
		return ""
	}
	if len(d) == 11 && d[0] == '8' { // local Kazakh format
		d = "7" + d[1:]
	}
	return "+" + d
}

func get(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(strings.TrimPrefix(k, "export "))
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}
