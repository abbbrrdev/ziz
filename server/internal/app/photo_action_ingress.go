package app

import (
	"context"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/photoaction"
	"github.com/rauan/ziz/internal/usage"
)

func (a *app) newPhotoReceiver(r router, groups *groupManager, rich *richManager) *photoManager {
	model := cloudPhotoLLM(a.cfg, a.usage)
	m := newPhotoManager(a, r, groups, rich, agent.NewPhotoClassifier(model), a.photoShop)
	if a.cfg.PhotoActions {
		m.actionClassifier = photoaction.New(model)
	}
	return m
}

func genericPhotoCaption(s string) bool {
	s = strings.ToLower(strings.TrimSpace(strings.Trim(s, " \t\n?!.,")))
	switch s {
	case "", "сделай", "что это", "добавь", "жаса", "бұл не", "қос", "do it", "what is this", "add":
		return true
	}
	return false
}

func (m *photoManager) actionPhoto(ctx context.Context, owner string, msg *group.Message, image []byte, mime, caption string) bool {
	if m.actionClassifier == nil || !m.a.cfg.PhotoActions || !genericPhotoCaption(caption) {
		return false
	}
	user := owner
	if msg != nil {
		user = msg.Author.ID
	}
	if !m.a.skillGate(user, "photo_actions") {
		return false
	}
	lang := m.a.userLang(user)
	in, err := photo.Normalize(photo.Input{Bytes: image, MIME: mime, Caption: caption})
	if err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.cant_parse_image", err.Error()))
		return true
	}
	result, err := m.actionClassifier.Classify(usage.With(ctx, owner, usage.FeaturePhoto), in, lang)
	if err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.classify_failed"))
		return true
	}
	m.handlePhotoAction(ctx, owner, msg, lang, result)
	return true
}

func (m *photoManager) handlePhotoAction(ctx context.Context, owner string, msg *group.Message, lang string, result photoaction.Classification) {
	text := strings.TrimSpace(result.Fields.Summary)
	if text == "" {
		text = i18n.T(lang, "photo.unsure_what_it_is")
	}
	if msg != nil {
		m.replyGroup(ctx, *msg, text)
	} else {
		_ = m.r.Send(ctx, owner, text)
	}
}
