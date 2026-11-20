// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func loadDesktopAndBrowser(c *Config) error {
	var err error
	c.DesktopAddr = get("ZIZ_DESKTOP_ADDR", "")
	c.DesktopURL = strings.TrimRight(get("ZIZ_DESKTOP_URL", ""), "/")
	if c.DesktopURL == "" && c.DesktopAddr != "" && !strings.HasPrefix(c.DesktopAddr, "0.0.0.0") && !strings.HasPrefix(c.DesktopAddr, ":") {
		c.DesktopURL = "http://" + c.DesktopAddr
	}
	if c.DesktopToken, err = resolveSecret(os.Getenv("ZIZ_DESKTOP_TOKEN")); err != nil {
		return fmt.Errorf("ZIZ_DESKTOP_TOKEN: %w", err)
	}
	switch strings.ToLower(get("ZIZ_IMESSAGE", "off")) {
	case "", "off", "false", "0":
		c.IMessage = false
	case "on", "true", "1":
		c.IMessage = true
	default:
		return errors.New("ZIZ_IMESSAGE must be on or off")
	}
	if c.IMessage {
		if !c.Has(ChannelIMessage) {
			return errors.New("ZIZ_IMESSAGE=on requires ZIZ_CHANNEL to include imessage")
		}
		c.IMessageAddr = strings.TrimSpace(get("ZIZ_IMESSAGE_ADDR", ""))
		if c.IMessageAddr == "" {
			return errors.New("ZIZ_IMESSAGE=on requires ZIZ_IMESSAGE_ADDR (a Tailscale listener such as 100.x.x.x:8789)")
		}
		token, tokenErr := resolveSecret(os.Getenv("ZIZ_IMESSAGE_RELAY_TOKEN"))
		if tokenErr != nil {
			return fmt.Errorf("ZIZ_IMESSAGE_RELAY_TOKEN: %w", tokenErr)
		}
		if len(token) < 32 {
			return errors.New("ZIZ_IMESSAGE_RELAY_TOKEN: use a random secret of at least 32 characters")
		}
		c.IMessageRelayTokenHash = sha256.Sum256([]byte(token))
	}
	if c.IMessageRelayAlertAfter, err = time.ParseDuration(get("ZIZ_IMESSAGE_RELAY_ALERT_AFTER", "5m")); err != nil || c.IMessageRelayAlertAfter <= 0 {
		return errors.New("ZIZ_IMESSAGE_RELAY_ALERT_AFTER: укажи положительную duration, например 5m")
	}
	if c.IMessageRelayAlertRepeat, err = time.ParseDuration(get("ZIZ_IMESSAGE_RELAY_ALERT_REPEAT", "2h")); err != nil || c.IMessageRelayAlertRepeat <= 0 {
		return errors.New("ZIZ_IMESSAGE_RELAY_ALERT_REPEAT: укажи положительную duration, например 2h")
	}
	c.DesktopOwner = NormalizeHandle(get("ZIZ_DESKTOP_OWNER", ""))
	c.ComputerModel = get("ZIZ_COMPUTER_MODEL", "gpt-6.1-sol")
	if c.DesktopSnapshotMaxNodes, err = strconv.Atoi(get("ZIZ_DESKTOP_SNAPSHOT_MAX_NODES", "300")); err != nil || c.DesktopSnapshotMaxNodes < 1 {
		return errors.New("ZIZ_DESKTOP_SNAPSHOT_MAX_NODES must be a positive integer")
	}
	c.BrowserBin = get("ZIZ_BROWSER_BIN", "google-chrome-stable")
	if c.BrowserMax, err = strconv.Atoi(get("ZIZ_BROWSER_MAX", "2")); err != nil || c.BrowserMax < 1 {
		return errors.New("ZIZ_BROWSER_MAX: укажи целое число не меньше 1")
	}
	switch strings.ToLower(get("ZIZ_BROWSERBASE", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Browserbase = true
	default:
		return errors.New("ZIZ_BROWSERBASE must be on or off")
	}
	if c.BrowserMaxSteps, err = strconv.Atoi(get("ZIZ_BROWSER_MAX_STEPS", "12")); err != nil || c.BrowserMaxSteps < 1 {
		return errors.New("ZIZ_BROWSER_MAX_STEPS: укажи целое число не меньше 1")
	}
	if c.BrowserDailySessions, err = strconv.Atoi(get("ZIZ_BROWSER_DAILY_SESSIONS", "3")); err != nil || c.BrowserDailySessions < 1 {
		return errors.New("ZIZ_BROWSER_DAILY_SESSIONS: укажи целое число не меньше 1")
	}
	c.BrowserDenyDomains = append([]string(nil), defaultBrowserDenyDomains...)
	for domain := range strings.SplitSeq(get("ZIZ_BROWSER_DENY_DOMAINS", ""), ",") {
		domain = strings.Trim(strings.ToLower(strings.TrimSpace(domain)), ".")
		if domain == "" || strings.ContainsAny(domain, "/:@") {
			if domain == "" {
				continue
			}
			return errors.New("ZIZ_BROWSER_DENY_DOMAINS: укажи домены через запятую, без URL")
		}
		c.BrowserDenyDomains = append(c.BrowserDenyDomains, domain)
	}
	c.DesktopOpen = !strings.EqualFold(get("ZIZ_DESKTOP_REGISTER", "open"), "closed")
	visionDefault := ""
	if c.Provider == "openai" {
		visionDefault = c.Model
	}
	c.VisionModel = get("ZIZ_VISION_MODEL", visionDefault)
	if c.DesktopToken != "" && len(c.DesktopToken) < 16 {
		return fmt.Errorf("ZIZ_DESKTOP_TOKEN: нужен длинный секрет (от 16 символов)")
	}
	if c.ZadarmaKey, err = resolveSecret(os.Getenv("ZIZ_ZADARMA_KEY")); err != nil {
		return fmt.Errorf("ZIZ_ZADARMA_KEY: %w", err)
	}
	if c.ZadarmaSecret, err = resolveSecret(os.Getenv("ZIZ_ZADARMA_SECRET")); err != nil {
		return fmt.Errorf("ZIZ_ZADARMA_SECRET: %w", err)
	}
	return nil
}
