// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func loadMediaAndMobile(c *Config) error {
	var err error
	switch strings.ToLower(get("ZIZ_STICKERS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Stickers = true
	default:
		return errors.New("ZIZ_STICKERS must be on or off")
	}
	if c.StickersPerDay, err = strconv.Atoi(get("ZIZ_STICKERS_PER_DAY", "2")); err != nil || c.StickersPerDay < 1 {
		return errors.New("ZIZ_STICKERS_PER_DAY must be a positive integer")
	}
	c.ImageProvider = strings.ToLower(strings.TrimSpace(get("ZIZ_IMAGE_PROVIDER", "openai")))
	if c.Stickers {
		switch c.ImageProvider {
		case "openai":
		default:
			return fmt.Errorf("ZIZ_IMAGE_PROVIDER=%q: пока реализован только openai", c.ImageProvider)
		}
		if c.ImageProvider == "openai" && c.OpenAIKey == "" {
			return errors.New("ZIZ_STICKERS включён с ZIZ_IMAGE_PROVIDER=openai, но нет OPENAI_API_KEY")
		}
	}
	c.ImageModel = strings.TrimSpace(get("ZIZ_IMAGE_MODEL", "gpt-image-1-mini"))
	switch strings.ToLower(get("ZIZ_PHOTO_EDIT", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.PhotoEdit = true
	default:
		return errors.New("ZIZ_PHOTO_EDIT must be on or off")
	}
	if c.PhotoEditPerDay, err = strconv.Atoi(get("ZIZ_PHOTO_EDIT_PER_DAY", "10")); err != nil || c.PhotoEditPerDay < 1 {
		return errors.New("ZIZ_PHOTO_EDIT_PER_DAY must be a positive integer")
	}
	if c.PhotoEdit && c.ImageProvider == "openai" && c.OpenAIKey == "" {
		return errors.New("ZIZ_PHOTO_EDIT включён с ZIZ_IMAGE_PROVIDER=openai, но нет OPENAI_API_KEY")
	}
	switch strings.ToLower(get("ZIZ_FLIGHTS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Flights = true
	default:
		return errors.New("ZIZ_FLIGHTS must be on or off")
	}
	if c.FlightsToken, err = resolveSecret(os.Getenv("ZIZ_FLIGHTS_TOKEN")); err != nil {
		return fmt.Errorf("ZIZ_FLIGHTS_TOKEN: %w", err)
	}
	c.FlightsMarker = strings.TrimSpace(get("ZIZ_FLIGHTS_MARKER", ""))
	if c.ProactiveMaxDay, err = strconv.Atoi(get("ZIZ_PROACTIVE_MAX_DAY", "3")); err != nil {
		return fmt.Errorf("ZIZ_PROACTIVE_MAX_DAY: %w", err)
	}
	if c.RecipesMax, err = strconv.Atoi(get("ZIZ_RECIPES_MAX", "10")); err != nil || c.RecipesMax < 1 {
		return errors.New("ZIZ_RECIPES_MAX: укажи целое число не меньше 1")
	}
	if c.GitHubOAuthClientID, err = resolveSecret(os.Getenv("ZIZ_GITHUB_OAUTH_CLIENT_ID")); err != nil {
		return fmt.Errorf("ZIZ_GITHUB_OAUTH_CLIENT_ID: %w", err)
	}
	if c.GitHubOAuthClientSecret, err = resolveSecret(os.Getenv("ZIZ_GITHUB_OAUTH_CLIENT_SECRET")); err != nil {
		return fmt.Errorf("ZIZ_GITHUB_OAUTH_CLIENT_SECRET: %w", err)
	}
	switch strings.ToLower(get("ZIZ_MOBILE", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Mobile = true
	default:
		return errors.New("ZIZ_MOBILE must be on or off")
	}
	switch strings.ToLower(get("ZIZ_HEROES", "off")) {
	case "", "off":
	case "on":
		c.Heroes = true
	default:
		return errors.New("ZIZ_HEROES must be on or off")
	}
	if c.Heroes && !c.Mobile {
		return errors.New("ZIZ_HEROES requires ZIZ_MOBILE=on")
	}
	c.MobileOrigins = nil
	for origin := range strings.SplitSeq(get("ZIZ_MOBILE_ORIGINS", ""), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			c.MobileOrigins = append(c.MobileOrigins, origin)
		}
	}
	if c.Mobile && len(c.SecretKey) == 0 {
		return errors.New("ZIZ_MOBILE включён, но нет ZIZ_SECRET_KEY (нужен для хранения токенов приложения)")
	}
	if c.Mobile && c.PublicURL == "" {
		return errors.New("ZIZ_MOBILE включён, но нет ZIZ_PUBLIC_URL (нужен HTTPS-адрес для приложения)")
	}
	switch strings.ToLower(get("ZIZ_PUSH", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Push = true
	default:
		return errors.New("ZIZ_PUSH must be on or off")
	}
	if c.PushPerHour, err = strconv.Atoi(get("ZIZ_PUSH_PER_HOUR", "20")); err != nil || c.PushPerHour < 1 {
		return errors.New("ZIZ_PUSH_PER_HOUR: укажи целое число не меньше 1")
	}
	if c.Push && !c.Mobile {
		return errors.New("ZIZ_PUSH включён, но нет ZIZ_MOBILE (push нужен только приложению)")
	}
	return nil
}
