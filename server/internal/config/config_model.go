// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func loadChannelsAndRouter(c *Config) error {
	var err error
	// Channels: ZIZ_CHANNEL=telegram | imessage | whatsapp, or several joined with commas.
	// Default: Telegram if a bot token is set, otherwise iMessage.
	def := ChannelIMessage
	if c.TelegramToken != "" {
		def = ChannelTelegram
	}
	for ch := range strings.SplitSeq(strings.ToLower(get("ZIZ_CHANNEL", def)), ",") {
		switch ch = strings.TrimSpace(ch); ch {
		case ChannelTelegram, ChannelIMessage, ChannelWhatsApp:
			if !slices.Contains(c.Channels, ch) {
				c.Channels = append(c.Channels, ch)
			}
		case "":
		default:
			return fmt.Errorf("ZIZ_CHANNEL: unknown channel %q (telegram | imessage | whatsapp)", ch)
		}
	}
	if c.Has(ChannelTelegram) && c.TelegramToken == "" {
		return errors.New("ZIZ_CHANNEL includes telegram but TELEGRAM_BOT_TOKEN is empty (get one from @BotFather)")
	}

	c.LocalURL = strings.TrimRight(get("ZIZ_LOCAL_URL", ""), "/")
	c.LocalModel = get("ZIZ_LOCAL_MODEL", "")
	if c.LocalKey, err = resolveSecret(os.Getenv("ZIZ_LOCAL_KEY")); err != nil {
		return fmt.Errorf("ZIZ_LOCAL_KEY: %w", err)
	}
	switch strings.ToLower(get("ZIZ_LOCAL_THINK", "")) {
	case "off", "false", "0":
		c.LocalNoThink = true
	case "on", "true", "1":
	default:
		c.LocalNoThink = defaultLocalNoThink(c.LocalModel)
	}
	if c.LocalTimeout, err = time.ParseDuration(get("ZIZ_LOCAL_TIMEOUT", "40s")); err != nil {
		return fmt.Errorf("ZIZ_LOCAL_TIMEOUT: %w", err)
	}
	if c.LocalMaxSteps, err = strconv.Atoi(get("ZIZ_LOCAL_MAX_STEPS", "4")); err != nil {
		return fmt.Errorf("ZIZ_LOCAL_MAX_STEPS: %w", err)
	}
	if c.LocalMaxInput, err = strconv.Atoi(get("ZIZ_LOCAL_MAX_INPUT", "700")); err != nil {
		return fmt.Errorf("ZIZ_LOCAL_MAX_INPUT: %w", err)
	}
	c.Router = strings.ToLower(get("ZIZ_ROUTER", "local-first"))
	switch c.Router {
	case "local-first", "cloud", "local":
	default:
		return fmt.Errorf("ZIZ_ROUTER must be local-first, cloud or local")
	}
	if c.LocalURL == "" || c.LocalModel == "" {
		c.Router = "cloud" // no local model configured
	}
	return nil
}
