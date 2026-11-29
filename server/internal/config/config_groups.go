// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func loadGroupsAndMessaging(c *Config) error {
	var err error
	c.Groups = strings.ToLower(get("ZIZ_GROUPS", "off"))
	switch c.Groups {
	case "off", "test", "live":
	default:
		return fmt.Errorf("ZIZ_GROUPS must be off, test or live")
	}
	c.GroupAllow = map[string]bool{}
	for h := range strings.SplitSeq(get("ZIZ_GROUP_ALLOW", ""), ",") {
		if h = NormalizeHandle(h); h != "" {
			c.GroupAllow[h] = true
		}
	}
	if c.GroupMaxDay, err = strconv.Atoi(get("ZIZ_GROUP_MAX_DAY", "100")); err != nil || c.GroupMaxDay < 1 {
		return errors.New("ZIZ_GROUP_MAX_DAY: укажи целое число не меньше 1")
	}
	switch strings.ToLower(get("ZIZ_GROUP_CATCHUP", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.GroupCatchup = true
	default:
		return errors.New("ZIZ_GROUP_CATCHUP must be on or off")
	}
	if c.GroupHistoryHours, err = strconv.Atoi(get("ZIZ_GROUP_HISTORY_HOURS", "48")); err != nil || c.GroupHistoryHours < 1 || c.GroupHistoryHours > 48 {
		return errors.New("ZIZ_GROUP_HISTORY_HOURS: укажи целое число от 1 до 48")
	}
	if c.GroupCatchup && c.Groups == "off" {
		return errors.New("ZIZ_GROUP_CATCHUP включён, но ZIZ_GROUPS=off")
	}
	switch strings.ToLower(get("ZIZ_IMESSAGE_GROUPS", "off")) {
	case "", "off", "false", "0":
		c.IMessageGroups = false
	case "on", "true", "1":
		c.IMessageGroups = true
	default:
		return errors.New("ZIZ_IMESSAGE_GROUPS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_TG_WIDGETS", "off")) {
	case "", "off", "false", "0":
		c.TGWidgets = false
	case "on", "true", "1":
		c.TGWidgets = true
	default:
		return errors.New("ZIZ_TG_WIDGETS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_BUTTONS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Buttons = true
	default:
		return errors.New("ZIZ_BUTTONS must be on or off")
	}
	if c.AltegioPartnerToken, err = resolveSecret(os.Getenv("ZIZ_ALTEGIO_PARTNER_TOKEN")); err != nil {
		return errors.New("ZIZ_ALTEGIO_PARTNER_TOKEN: invalid secret reference")
	}
	switch strings.ToLower(get("ZIZ_BUSINESS_MODE", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.BusinessMode = true
	default:
		return errors.New("ZIZ_BUSINESS_MODE must be on or off")
	}
	switch strings.ToLower(get("ZIZ_TG_BUSINESS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.TGBusiness = true
	default:
		return errors.New("ZIZ_TG_BUSINESS must be on or off")
	}
	if c.TGBusinessTTLDays, err = strconv.Atoi(get("ZIZ_TG_BUSINESS_TTL_DAYS", "7")); err != nil || c.TGBusinessTTLDays < 1 {
		return errors.New("ZIZ_TG_BUSINESS_TTL_DAYS must be a positive integer")
	}
	if (c.TGBusiness || c.BusinessMode) && !c.Has(ChannelTelegram) {
		return errors.New("Telegram Business включён, но ZIZ_CHANNEL не содержит telegram")
	}
	c.TGBusinessTestTo = strings.TrimSpace(get("ZIZ_TG_BUSINESS_TEST_TO", ""))
	if c.TGBusinessTestTo != "" {
		id, ok := strings.CutPrefix(c.TGBusinessTestTo, "tg:")
		if !ok {
			return errors.New("ZIZ_TG_BUSINESS_TEST_TO должен быть tg:<chat_id>")
		}
		if chatID, parseErr := strconv.ParseInt(id, 10, 64); parseErr != nil || chatID == 0 {
			return errors.New("ZIZ_TG_BUSINESS_TEST_TO должен содержать числовой chat_id")
		}
	}
	return nil
}
