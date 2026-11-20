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

func loadGoogleAndDocs(c *Config) error {
	var err error
	if c.GoogleClientID, err = resolveSecret(os.Getenv("ZIZ_GOOGLE_CLIENT_ID")); err != nil {
		return fmt.Errorf("ZIZ_GOOGLE_CLIENT_ID: %w", err)
	}
	if c.GoogleClientSecret, err = resolveSecret(os.Getenv("ZIZ_GOOGLE_CLIENT_SECRET")); err != nil {
		return fmt.Errorf("ZIZ_GOOGLE_CLIENT_SECRET: %w", err)
	}
	if c.GoogleClientID != "" {
		if c.PublicURL == "" {
			return errors.New("ZIZ_GOOGLE_CLIENT_ID задан, но нет ZIZ_PUBLIC_URL (нужен для /oauth/google/callback, см. docs/tasks/00-public-url.md)")
		}
		if len(c.SecretKey) == 0 {
			return errors.New("ZIZ_GOOGLE_CLIENT_ID задан, но нет ZIZ_SECRET_KEY (нужен для шифрования токенов)")
		}
	}
	if c.MailPoll, err = time.ParseDuration(get("ZIZ_MAIL_POLL", "5m")); err != nil {
		return fmt.Errorf("ZIZ_MAIL_POLL: %w", err)
	}
	c.MailTestTo = strings.TrimSpace(get("ZIZ_MAIL_TEST_TO", ""))
	if c.MailNotifyLimit, err = strconv.Atoi(get("ZIZ_MAIL_NOTIFY_LIMIT", "5")); err != nil {
		return fmt.Errorf("ZIZ_MAIL_NOTIFY_LIMIT: %w", err)
	}
	switch strings.ToLower(get("ZIZ_CLASSROOM", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Classroom = true
	default:
		return errors.New("ZIZ_CLASSROOM must be on or off")
	}
	switch strings.ToLower(get("ZIZ_GTASKS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.GTasks = true
	default:
		return errors.New("ZIZ_GTASKS must be on or off")
	}
	c.GTasks = c.GTasks || c.Classroom
	if (c.GTasks || c.Classroom) && c.GoogleClientID == "" {
		return errors.New("ZIZ_GTASKS или ZIZ_CLASSROOM включён, но нет ZIZ_GOOGLE_CLIENT_ID")
	}
	switch strings.ToLower(get("ZIZ_DOCS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Docs = true
	default:
		return errors.New("ZIZ_DOCS must be on or off")
	}
	if c.DocsPerUser, err = strconv.Atoi(get("ZIZ_DOCS_PER_USER", "20")); err != nil || c.DocsPerUser < 1 {
		return errors.New("ZIZ_DOCS_PER_USER must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_DOC_TEMPLATES", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.DocTemplates = true
	default:
		return errors.New("ZIZ_DOC_TEMPLATES must be on or off")
	}
	if c.Docs && c.PublicURL == "" {
		return errors.New("ZIZ_DOCS включён, но нет ZIZ_PUBLIC_URL (нужна публичная ссылка для скачивания)")
	}
	c.DocsGenModel = strings.ToLower(get("ZIZ_DOCS_GEN_MODEL", "auto"))
	switch c.DocsGenModel {
	case "local", "cloud", "auto":
	default:
		return errors.New("ZIZ_DOCS_GEN_MODEL must be local, cloud or auto")
	}
	if c.DocsGenTimeout, err = time.ParseDuration(get("ZIZ_DOCS_GEN_TIMEOUT", "60s")); err != nil {
		return fmt.Errorf("ZIZ_DOCS_GEN_TIMEOUT: %w", err)
	}
	switch strings.ToLower(get("ZIZ_DOCS_FACTCHECK", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.DocsFactcheck = true
	default:
		return errors.New("ZIZ_DOCS_FACTCHECK must be on or off")
	}
	switch strings.ToLower(get("ZIZ_DOCS_IMAGES", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.DocsImages = true
	default:
		return errors.New("ZIZ_DOCS_IMAGES must be on or off")
	}
	switch strings.ToLower(get("ZIZ_RESEARCH", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Research = true
	default:
		return errors.New("ZIZ_RESEARCH must be on or off")
	}
	if c.ResearchMaxPages, err = strconv.Atoi(get("ZIZ_RESEARCH_MAX_PAGES", "25")); err != nil || c.ResearchMaxPages < 1 {
		return errors.New("ZIZ_RESEARCH_MAX_PAGES: укажи целое число не меньше 1")
	}
	if c.ResearchTimeout, err = time.ParseDuration(get("ZIZ_RESEARCH_TIMEOUT", "300s")); err != nil || c.ResearchTimeout <= 0 {
		return errors.New("ZIZ_RESEARCH_TIMEOUT: укажи положительную длительность, например 300s")
	}
	if c.Research && !c.Docs {
		return errors.New("ZIZ_RESEARCH включён, но ZIZ_DOCS выключен (отчёт доставляется через doc_create)")
	}
	return nil
}
