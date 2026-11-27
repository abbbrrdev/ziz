package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/rich"
)

const oauthNoticeKind = "button_oauth_security"

type oauthNoticeAction struct {
	Provider   string `json:"provider"`
	Name       string `json:"name"`
	Generation string `json:"generation"`
}

// sendOAuthNotice sends the security notice directly, never through the model.
// The opaque action ID is owner-bound; its payload identifies a single grant.
func (a *app) sendOAuthNotice(ctx context.Context, d *dispatcher, owner, provider, name, account, generation string) error {
	lang := a.userLang(owner)
	if account == "" {
		account = i18n.T(lang, "oauth.account_unknown")
	}
	displayName := name
	if provider == "github" {
		displayName = "GitHub"
	}
	title := i18n.T(lang, "oauth.connected", displayName, account)
	if provider == "google" {
		title += "\n" + i18n.T(lang, "oauth.google_revoke_all")
	}
	label := i18n.T(lang, "oauth.not_me")
	payload, err := json.Marshal(oauthNoticeAction{Provider: provider, Name: name, Generation: generation})
	if err != nil {
		return err
	}
	if a.actions == nil {
		return errors.New("OAuth security actions unavailable")
	}
	batch, acts, err := a.actions.CreateBatch(owner, "", "", "", oauthNoticeKind, title, []string{label}, []string{string(payload)})
	if err != nil {
		return err
	}
	options := rich.Options{Title: title, Items: []rich.Option{{Title: label, Choice: string(payload)}}}
	r, ok := d.out.(router)
	if !ok {
		return d.out.Send(ctx, owner, numberedOptions(options, lang))
	}
	if strings.HasPrefix(owner, "tg:") && r.tg != nil {
		return newRichManager(a, r, nil).showTelegram(ctx, owner, options, batch, acts, "")
	}
	return r.Send(ctx, owner, numberedOptions(options, lang))
}

// handleOAuthNoticeAction only handles server-created, already owner-checked actions.
func (a *app) handleOAuthNoticeAction(ctx context.Context, r router, owner string, act action.Action) bool {
	batch, ok := a.actions.Batch(act.BatchID)
	if !ok || batch.Kind != oauthNoticeKind || act.Owner != owner || batch.Owner != owner {
		return false
	}
	var p oauthNoticeAction
	if json.Unmarshal([]byte(act.Payload), &p) != nil || p.Generation == "" {
		return true
	}
	lang := a.userLang(owner)
	var err error
	switch p.Provider {
	case "google":
		err = a.google.DisconnectGeneration(ctx, owner, p.Generation)
	case "github":
		if a.githubOAuth == nil {
			err = errors.New("provider unavailable")
		} else {
			err = a.githubOAuth.RevokeGeneration(ctx, owner, p.Name, p.Generation)
		}
	case "mcp":
		if a.connectorOAuth == nil {
			err = errors.New("provider unavailable")
		} else {
			err = a.connectorOAuth.RevokeGeneration(ctx, owner, p.Name, p.Generation)
		}
	default:
		err = errors.New("unknown provider")
	}
	if err != nil {
		if errors.Is(err, google.ErrStaleGeneration) || errors.Is(err, connector.ErrStaleGeneration) {
			_ = r.Send(ctx, owner, i18n.T(lang, "oauth.disconnect_stale"))
			return true
		}
		if errors.Is(err, connector.ErrRevocationUnsupported) {
			_ = r.Send(ctx, owner, i18n.T(lang, "oauth.disconnect_manual"))
			return true
		}
		_ = r.Send(ctx, owner, i18n.T(lang, "oauth.disconnect_failed"))
		_ = a.sendOAuthNotice(ctx, &dispatcher{out: r}, owner, p.Provider, p.Name, "", p.Generation)
		return true
	}
	_ = r.Send(ctx, owner, i18n.T(lang, "oauth.disconnected", p.Name))
	return true
}

// A grant is never left usable by Ziz if the owner could not be notified.
func (a *app) notifyOAuthConnected(ctx context.Context, d *dispatcher, owner, provider, name string) error {
	var generation string
	var err error
	if provider == "google" {
		generation, err = a.google.Generation(owner)
	} else {
		generation, err = a.connectors.Generation(owner, name)
	}
	if err != nil {
		return err
	}
	account := a.connectedAccount(ctx, owner, provider, name)
	if err = a.sendOAuthNotice(ctx, d, owner, provider, name, account, generation); err == nil {
		return nil
	}
	a.log.Error("oauth security notice delivery failed")
	// Request cancellation must not prevent disabling the newly connected grant.
	cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch provider {
	case "google":
		_ = a.google.DisconnectGeneration(cleanup, owner, generation)
	case "github":
		_ = a.githubOAuth.RevokeGeneration(cleanup, owner, name, generation)
	case "mcp":
		_ = a.connectorOAuth.RevokeGeneration(cleanup, owner, name, generation)
	}
	return errors.New("security notice delivery failed")
}
