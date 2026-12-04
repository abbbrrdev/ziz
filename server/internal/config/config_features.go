// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func loadFeatureToggles(c *Config) error {
	var err error
	if c.TwoGISKey, err = resolveSecret(os.Getenv("ZIZ_2GIS_KEY")); err != nil {
		return fmt.Errorf("ZIZ_2GIS_KEY: %w", err)
	}
	if c.TwoGISLimit, err = strconv.Atoi(get("ZIZ_2GIS_MONTHLY_LIMIT", "1000")); err != nil || c.TwoGISLimit < 0 {
		return errors.New("ZIZ_2GIS_MONTHLY_LIMIT: укажи число запросов в месяц, например 1000")
	}
	c.Outreach = strings.ToLower(get("ZIZ_OUTREACH", "test"))
	switch c.Outreach {
	case "off", "test", "live":
	default:
		return fmt.Errorf("ZIZ_OUTREACH must be off, test or live")
	}
	c.OutreachTestTo = NormalizeHandle(get("ZIZ_OUTREACH_TEST_TO", ""))
	if c.OutreachTimeout, err = time.ParseDuration(get("ZIZ_OUTREACH_TIMEOUT", "15m")); err != nil {
		return fmt.Errorf("ZIZ_OUTREACH_TIMEOUT: %w", err)
	}
	switch strings.ToLower(get("ZIZ_RFQ", "off")) {
	case "", "off", "false", "0":
		c.RFQ = false
	case "on", "true", "1":
		c.RFQ = true
	default:
		return errors.New("ZIZ_RFQ must be on or off")
	}
	if c.RFQTimeout, err = time.ParseDuration(get("ZIZ_RFQ_TIMEOUT", "3h")); err != nil || c.RFQTimeout <= 0 {
		return errors.New("ZIZ_RFQ_TIMEOUT: укажи положительную длительность, например 3h")
	}
	switch strings.ToLower(get("ZIZ_PHOTOS", "off")) {
	case "", "off", "false", "0":
		c.Photos = false
	case "on", "true", "1":
		c.Photos = true
	default:
		return errors.New("ZIZ_PHOTOS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_PHOTO_SHOP", "off")) {
	case "", "off", "false", "0":
		c.PhotoShop = false
	case "on", "true", "1":
		c.PhotoShop = true
	default:
		return errors.New("ZIZ_PHOTO_SHOP must be on or off")
	}
	switch strings.ToLower(get("ZIZ_PHOTO_ACTIONS", "off")) {
	case "", "off", "false", "0":
		c.PhotoActions = false
	case "on", "true", "1":
		c.PhotoActions = true
	default:
		return errors.New("ZIZ_PHOTO_ACTIONS must be on or off")
	}
	// Bank-statement PDFs are parsed locally and only on an explicit opt-in.
	switch strings.ToLower(get("ZIZ_STATEMENTS", "off")) {
	case "", "off", "false", "0":
		c.Statements = false
	case "on", "true", "1":
		c.Statements = true
	default:
		return errors.New("ZIZ_STATEMENTS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_BIRTHDAYS", "off")) {
	case "", "off", "false", "0":
		c.Birthdays = false
	case "on", "true", "1":
		c.Birthdays = true
	default:
		return errors.New("ZIZ_BIRTHDAYS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_GOV", "off")) {
	case "", "off", "false", "0":
		c.Gov = false
	case "on", "true", "1":
		c.Gov = true
	default:
		return errors.New("ZIZ_GOV must be on or off")
	}
	switch strings.ToLower(get("ZIZ_PLATONUS", "off")) {
	case "", "off", "false", "0":
		c.Platonus = false
	case "on", "true", "1":
		c.Platonus = true
	default:
		return errors.New("ZIZ_PLATONUS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_KINO_BOOKING", "off")) {
	case "", "off", "false", "0":
		c.KinoBooking = false
	case "on", "true", "1":
		c.KinoBooking = true
	default:
		return errors.New("ZIZ_KINO_BOOKING must be on or off")
	}
	switch strings.ToLower(get("ZIZ_TICKETON_BOOKING", "off")) {
	case "", "off", "false", "0":
		c.TicketonBooking = false
	case "on", "true", "1":
		c.TicketonBooking = true
	default:
		return errors.New("ZIZ_TICKETON_BOOKING must be on or off")
	}
	switch strings.ToLower(get("ZIZ_SITES", "off")) {
	case "", "off", "false", "0":
		c.Sites = false
	case "on", "true", "1":
		c.Sites = true
	default:
		return errors.New("ZIZ_SITES must be on or off")
	}
	switch strings.ToLower(get("ZIZ_BOARDGAMES", "off")) {
	case "", "off", "false", "0":
		c.Boardgames = false
	case "on", "true", "1":
		c.Boardgames = true
	default:
		return errors.New("ZIZ_BOARDGAMES must be on or off")
	}
	switch strings.ToLower(get("ZIZ_MEETUP", "off")) {
	case "", "off":
		c.Meetup = false
	case "on":
		c.Meetup = true
	default:
		return errors.New("ZIZ_MEETUP must be on or off")
	}
	switch strings.ToLower(get("ZIZ_COMMUNITIES", "off")) {
	case "", "off", "false", "0":
		c.Communities = false
	case "on", "true", "1":
		c.Communities = true
	default:
		return errors.New("ZIZ_COMMUNITIES must be on or off")
	}
	c.CommunityTopics = nil
	for _, topic := range strings.Split(get("ZIZ_COMMUNITY_TOPICS", "футбол,падел-теннис,настолки,бег"), ",") {
		if topic = strings.TrimSpace(topic); topic != "" {
			c.CommunityTopics = append(c.CommunityTopics, topic)
		}
	}
	if c.CommunityReportThreshold, err = strconv.Atoi(get("ZIZ_COMMUNITY_REPORT_THRESHOLD", "3")); err != nil || c.CommunityReportThreshold < 1 {
		return errors.New("ZIZ_COMMUNITY_REPORT_THRESHOLD must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_RECIPE_GALLERY", "off")) {
	case "", "off", "false", "0":
		c.RecipeGallery = false
	case "on", "true", "1":
		c.RecipeGallery = true
	default:
		return errors.New("ZIZ_RECIPE_GALLERY must be on or off")
	}
	switch strings.ToLower(get("ZIZ_CODE_AGENTS", "off")) {
	case "", "off", "false", "0":
		c.CodeAgents = false
	case "on", "true", "1":
		c.CodeAgents = true
	default:
		return errors.New("ZIZ_CODE_AGENTS must be on or off")
	}
	if c.SitesPerUser, err = strconv.Atoi(get("ZIZ_SITES_PER_USER", "3")); err != nil || c.SitesPerUser < 1 {
		return errors.New("ZIZ_SITES_PER_USER must be a positive integer")
	}
	c.SitesUnlimitedHandles = map[string]bool{}
	for h := range strings.SplitSeq(os.Getenv("ZIZ_SITES_UNLIMITED_HANDLES"), ",") {
		if h = NormalizeHandle(h); h != "" {
			c.SitesUnlimitedHandles[h] = true
		}
	}
	switch strings.ToLower(get("ZIZ_WATCHERS", "off")) {
	case "", "off", "false", "0":
		c.Watchers = false
	case "on", "true", "1":
		c.Watchers = true
	default:
		return errors.New("ZIZ_WATCHERS must be on or off")
	}
	if c.WatchersPerUser, err = strconv.Atoi(get("ZIZ_WATCHERS_PER_USER", "5")); err != nil || c.WatchersPerUser < 1 {
		return errors.New("ZIZ_WATCHERS_PER_USER must be a positive integer")
	}
	if c.WatchExpiryDays, err = strconv.Atoi(get("ZIZ_WATCH_EXPIRY_DAYS", "14")); err != nil || c.WatchExpiryDays < 1 {
		return errors.New("ZIZ_WATCH_EXPIRY_DAYS must be a positive integer")
	}
	if c.WatchMaxDay, err = strconv.Atoi(get("ZIZ_WATCH_MAX_DAY", "10")); err != nil || c.WatchMaxDay < 1 {
		return errors.New("ZIZ_WATCH_MAX_DAY must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_ELDER", "off")) {
	case "", "off", "false", "0":
		c.Elder = false
	case "on", "true", "1":
		c.Elder = true
	default:
		return errors.New("ZIZ_ELDER must be on or off")
	}
	if c.ElderCallsMaxDay, err = strconv.Atoi(get("ZIZ_ELDER_CALLS_MAX_DAY", "4")); err != nil || c.ElderCallsMaxDay < 1 {
		return errors.New("ZIZ_ELDER_CALLS_MAX_DAY must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_HELPERS", "off")) {
	case "", "off", "false", "0":
		c.Helpers = false
	case "on", "true", "1":
		c.Helpers = true
	default:
		return errors.New("ZIZ_HELPERS must be on or off")
	}
	if c.HelpersPerUser, err = strconv.Atoi(get("ZIZ_HELPERS_PER_USER", "5")); err != nil || c.HelpersPerUser < 1 {
		return errors.New("ZIZ_HELPERS_PER_USER must be a positive integer")
	}
	if c.HelpersMaxDay, err = strconv.Atoi(get("ZIZ_HELPERS_MAX_DAY", "6")); err != nil || c.HelpersMaxDay < 1 {
		return errors.New("ZIZ_HELPERS_MAX_DAY must be a positive integer")
	}
	c.PhotoModel = get("ZIZ_PHOTO_MODEL", c.Model)
	return nil
}
