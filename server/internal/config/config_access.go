// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

func loadAccessAndOperators(c *Config) error {
	var err error
	c.AllowedHandles = map[string]bool{}
	for h := range strings.SplitSeq(os.Getenv("ZIZ_ALLOWED_HANDLES"), ",") {
		if h = NormalizeHandle(h); h != "" {
			c.AllowedHandles[h] = true
		}
	}
	c.Access = strings.ToLower(strings.TrimSpace(get("ZIZ_ACCESS", "allowlist")))
	switch c.Access {
	case "allowlist", "invite", "open":
	default:
		return errors.New("ZIZ_ACCESS must be allowlist, invite, or open")
	}
	if c.NewUsersPerDay, err = strconv.Atoi(get("ZIZ_NEW_USERS_PER_DAY", "10")); err != nil || c.NewUsersPerDay < 0 {
		return errors.New("ZIZ_NEW_USERS_PER_DAY must be a non-negative integer")
	}
	if c.InvitesPerUser, err = strconv.Atoi(get("ZIZ_INVITES_PER_USER", "0")); err != nil || c.InvitesPerUser < 0 {
		return errors.New("ZIZ_INVITES_PER_USER must be a non-negative integer")
	}
	// PrivacyURL is resolved against PublicURL further down (ZIZ_PUBLIC_URL
	// is parsed later in Load): an empty ZIZ_PRIVACY_URL must become a full
	// "https://.../privacy" address, never the bare "/privacy" it used to
	// default to — Telegram renders a message that starts with "/" as a
	// bot command, not a link.
	c.PrivacyURL = strings.TrimSpace(get("ZIZ_PRIVACY_URL", ""))
	c.PrivacyVersion = strings.TrimSpace(get("ZIZ_PRIVACY_VERSION", "v1"))
	if c.PrivacyVersion == "" {
		return errors.New("ZIZ_PRIVACY_VERSION must not be empty")
	}
	c.OperatorChat = strings.TrimSpace(get("ZIZ_OPERATOR_CHAT", ""))
	if c.OperatorChat != "" && !strings.HasPrefix(c.OperatorChat, "tg:") {
		c.OperatorChat = "tg:" + c.OperatorChat
	}
	c.Operators = map[string]string{}
	for entry := range strings.SplitSeq(get("ZIZ_OPERATORS", ""), ",") {
		handle, name, _ := strings.Cut(strings.TrimSpace(entry), "=")
		if handle = NormalizeHandle(handle); handle != "" {
			// Keep old handle-only configuration working without ever exposing
			// the internal transport identifier to the person in the chat.
			c.Operators[handle] = strings.TrimSpace(name)
		}
	}
	switch strings.ToLower(get("ZIZ_USAGE", "off")) {
	case "", "off", "false", "0":
		c.Usage = false
	case "on", "true", "1":
		c.Usage = true
	default:
		return errors.New("ZIZ_USAGE must be on or off")
	}
	c.UsageDailyReport = strings.TrimSpace(get("ZIZ_USAGE_DAILY_REPORT", "off"))
	if c.UsageDailyReport == "" {
		c.UsageDailyReport = "off"
	}
	if !strings.EqualFold(c.UsageDailyReport, "off") {
		if _, err := time.Parse("15:04", c.UsageDailyReport); err != nil {
			return errors.New("ZIZ_USAGE_DAILY_REPORT must be off or HH:MM")
		}
	}
	if c.UsageDailyLimitUSD, err = strconv.ParseFloat(get("ZIZ_USAGE_DAILY_LIMIT_USD", "0"), 64); err != nil || c.UsageDailyLimitUSD < 0 {
		return errors.New("ZIZ_USAGE_DAILY_LIMIT_USD must be a non-negative number")
	}
	return nil
}
