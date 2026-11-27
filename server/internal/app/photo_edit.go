package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photoedit"
	"github.com/rauan/ziz/internal/usage"
)

// wirePhotoEdit opens data/photo_edit.json and, when ZIZ_PHOTO_EDIT is on,
// wires photoEditManager into the photo pipeline (see photo_ingress.go and
// photo.go's ambiguity buttons) — задача 38. A missing image-provider key
// still turns the feature "on": add_caption never needs it (drawn by code,
// see internal/photoedit/caption.go), and the other four actions refuse
// clearly instead of silently disappearing — same convention as
// wireStickers.
func (a *app) wirePhotoEdit(r router) error {
	if !a.cfg.PhotoEdit {
		return nil
	}
	store, err := photoedit.Open(a.cfg.DataDir, a.cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("photoedit: %w", err)
	}
	var editor photoedit.Editor
	model := a.cfg.ImageModel
	switch a.cfg.ImageProvider {
	case "openai":
		if c := photoedit.NewOpenAIEditor(a.cfg.OpenAIKey, model); c != nil {
			editor = c
		} else {
			a.log.Warn("photoedit: ZIZ_IMAGE_PROVIDER=openai but OPENAI_API_KEY is empty — only add_caption will work")
		}
	}
	a.photoEdit = &photoEditManager{a: a, r: r, store: store, editor: editor, model: model, perDay: a.cfg.PhotoEditPerDay}
	return nil
}

// photoEditManager implements задача 38: an explicit caption ("убери фон",
// "сделай фото для резюме"…) or a button pick after the Product-kind
// ambiguity prompt (photo.go) runs one edit action and delivers the result
// as a file — never compressed, never silent on failure.
type photoEditManager struct {
	a      *app
	r      router
	store  *photoedit.Store
	editor photoedit.Editor
	model  string
	perDay int
}

// MaybeHandle is photo_ingress.go's hook: an explicit edit request in the
// caption is handled end to end — true either way (including a refusal),
// so callers never fall through to the ordinary photo pipeline once a
// caption clearly asked for an edit. false means the caption didn't name
// one at all.
func (m *photoEditManager) MaybeHandle(ctx context.Context, owner string, image []byte, mime, caption string) bool {
	action, text, ok := photoedit.DetectAction(caption)
	if !ok {
		return false
	}
	m.run(ctx, owner, image, mime, action, text, caption)
	return true
}

// Run executes one edit action already known to be wanted — from a caption
// match (MaybeHandle) or from photo.go's ambiguity-button follow-up, which
// has no caption of its own to re-scan for a refusal, so it passes
// whatever free text the person actually typed instead.
func (m *photoEditManager) Run(ctx context.Context, owner string, image []byte, mime string, action photoedit.Action, captionText, refusalSource string) {
	m.run(ctx, owner, image, mime, action, captionText, refusalSource)
}

func (m *photoEditManager) run(ctx context.Context, owner string, image []byte, mime string, action photoedit.Action, captionText, refusalSource string) {
	lang := m.a.userLang(owner)
	if reason := photoedit.RefusalReason(refusalSource, lang); reason != "" {
		_ = m.r.Send(ctx, owner, reason)
		return
	}
	date := m.a.now().In(m.a.cfg.Location).Format(time.DateOnly)
	if !m.store.Allow(owner, date, m.perDay) {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photoedit.daily_limit", m.perDay))
		return
	}
	stop := showTyping(ctx, m.r, owner)
	result, mimeOut, err := m.edit(ctx, image, mime, action, captionText)
	stop()
	if err != nil {
		m.a.log.Warn("photoedit: edit", "owner", owner, "action", action, "err", err)
		switch {
		case errors.Is(err, errPhotoEditNoCaptionText):
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photoedit.no_caption_text"))
		case errors.Is(err, photoedit.ErrUnsupported):
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photoedit.not_configured"))
		default:
			_ = m.r.Send(ctx, owner, i18n.T(lang, "photoedit.edit_failed", err.Error()))
		}
		return
	}
	if err := m.store.Mark(owner, date); err != nil {
		m.a.log.Warn("photoedit: mark daily limit", "owner", owner, "err", err)
	}
	if action != photoedit.AddCaption {
		if _, err := m.a.usage.RecordContext(usage.With(ctx, owner, usage.FeaturePhotoEdit),
			usage.Event{Provider: "openai", Model: m.model, Requests: 1}); err != nil {
			m.a.log.Warn("photoedit: record usage", "owner", owner, "err", err)
		}
	}
	if err := m.r.SendDocument(ctx, owner, "photo."+extFor(mimeOut), result); err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photoedit.send_failed"))
	}
}

// errPhotoEditNoCaptionText is a sentinel, not prose — run's error handling
// picks the translated message, so this text (never shown to anyone) only
// needs to be distinct enough to identify.
var errPhotoEditNoCaptionText = errors.New("no caption text given")

func (m *photoEditManager) edit(ctx context.Context, image []byte, mime string, action photoedit.Action, captionText string) ([]byte, string, error) {
	if action == photoedit.AddCaption {
		if strings.TrimSpace(captionText) == "" {
			return nil, "", errPhotoEditNoCaptionText
		}
		return photoedit.DrawCaption(image, captionText)
	}
	if m.editor == nil {
		return nil, "", photoedit.ErrUnsupported
	}
	res, err := m.editor.Edit(ctx, photoedit.Request{Image: image, MIME: mime, Action: action})
	if err != nil {
		return nil, "", err
	}
	return res.Image, res.MIME, nil
}

func extFor(mime string) string {
	if mime == "image/jpeg" {
		return "jpg"
	}
	return "png"
}
