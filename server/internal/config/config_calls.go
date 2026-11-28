// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func loadCalls(c *Config) error {
	var err error
	c.Calls = strings.ToLower(get("ZIZ_CALLS", "test"))
	switch c.Calls {
	case "off", "test", "live":
	default:
		return fmt.Errorf("ZIZ_CALLS must be off, test or live")
	}
	switch strings.ToLower(get("ZIZ_LIVE_CALLS", "off")) {
	case "on":
		c.LiveCalls = true
	case "off":
		c.LiveCalls = false
	default:
		return fmt.Errorf("ZIZ_LIVE_CALLS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_CALLS_DIRECT", "off")) {
	case "on":
		c.CallsDirect = true
	case "off":
		c.CallsDirect = false
	default:
		return fmt.Errorf("ZIZ_CALLS_DIRECT must be on or off")
	}
	c.SIPServer = get("ZIZ_SIP_SERVER", "pbx.zadarma.com")
	c.SIPUser = get("ZIZ_SIP_USER", "")
	if c.SIPPassword, err = resolveSecret(os.Getenv("ZIZ_SIP_PASSWORD")); err != nil {
		return fmt.Errorf("ZIZ_SIP_PASSWORD: %w", err)
	}
	c.CallerID = get("ZIZ_CALLER_ID", "")
	c.STUN = get("ZIZ_STUN", "stun.l.google.com:19302")
	if strings.EqualFold(c.STUN, "off") {
		c.STUN = ""
	}
	c.VoiceModel = get("ZIZ_VOICE_MODEL", "gpt-realtime-2.1")
	c.Voice = get("ZIZ_VOICE", "marin")
	c.DialFormat = get("ZIZ_DIAL_FORMAT", "8")
	if c.CallMax, err = time.ParseDuration(get("ZIZ_CALL_MAX", "3m")); err != nil {
		return fmt.Errorf("ZIZ_CALL_MAX: %w", err)
	}
	if c.CallsUserMaxDay, err = strconv.Atoi(get("ZIZ_CALLS_USER_MAX_DAY", "5")); err != nil {
		return fmt.Errorf("ZIZ_CALLS_USER_MAX_DAY: %w", err)
	}
	if c.HoldMax, err = time.ParseDuration(get("ZIZ_HOLD_MAX", "60m")); err != nil {
		return fmt.Errorf("ZIZ_HOLD_MAX: %w", err)
	}
	if c.HoldPerDay, err = strconv.Atoi(get("ZIZ_HOLD_PER_DAY", "3")); err != nil {
		return fmt.Errorf("ZIZ_HOLD_PER_DAY: %w", err)
	}
	for _, n := range strings.Split(get("ZIZ_HOLD_ALLOW", ""), ",") {
		if n = strings.TrimSpace(n); n != "" {
			c.HoldAllow = append(c.HoldAllow, n)
		}
	}
	return nil
}
