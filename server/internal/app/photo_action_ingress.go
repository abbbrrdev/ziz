package app

import (
	"context"
	"encoding/json"
	"errors"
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

// Strip only a leading address to the bot from an already addressed group message.
func actionGroupCaption(msg *group.Message, caption string) string {
	if msg == nil || !msg.AddressedToZiz {
		return caption
	}
	s := strings.TrimSpace(caption)
	if strings.HasPrefix(s, "@") {
		if end := strings.IndexAny(s, " ,:\n\t"); end >= 0 {
			s = s[end:]
		} else {
			return ""
		}
	} else {
		lower := strings.ToLower(s)
		for _, prefix := range []string{"ziz", "зиз"} {
			if strings.HasPrefix(lower, prefix) && (len(s) == len(prefix) || strings.ContainsAny(s[len(prefix):len(prefix)+1], " ,:!?")) {
				s = s[len(prefix):]
				break
			}
		}
	}
	return strings.TrimSpace(strings.TrimLeft(s, " ,:!?"))
}

func (m *photoManager) actionPhoto(ctx context.Context, owner string, msg *group.Message, image []byte, mime, caption string) bool {
	caption = actionGroupCaption(msg, caption)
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
	if lang == "" {
		lang = "ru"
	}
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

// A later image invalidates old confirmations before it is processed.
func (m *photoManager) invalidatePhotoProposal(owner string) {
	if m.a.cfg == nil || !m.a.cfg.PhotoActions || m.a.pending == nil {
		return
	}
	batches, err := m.a.pending.InvalidatePhoto(owner)
	if err != nil {
		m.a.log.Warn("photo action: invalidate pending", "err", err)
		return
	}
	if m.a.actions != nil {
		for _, id := range batches {
			if err := m.a.actions.DeleteBatch(id); err != nil {
				m.a.log.Warn("photo action: remove card", "err", err)
			}
		}
	}
}

// A precise date reply completes only the matching, still-live clarification.
func (m *photoManager) photoDateReply(ctx context.Context, owner string, msg *group.Message, author, text string) bool {
	if m.a.cfg == nil || !m.a.cfg.PhotoActions || m.a.pending == nil || !m.a.skillGate(author, "photo_actions") {
		return false
	}
	text = strings.TrimSpace(actionGroupCaption(msg, text))
	action, ok := m.a.pending.PhotoClarification(owner, author)
	if !ok {
		return false
	}
	var c photoaction.Classification
	if json.Unmarshal(action.Args, &c) != nil || c.Kind != photoaction.Event {
		return false
	}
	at, err := parsePhotoClarification(text, c.Fields.StartsAt, m.now())
	if err != nil {
		if errors.Is(err, errPhotoDateTimeMissing) {
			m.photoActionReply(ctx, owner, msg, i18n.T(m.a.userLang(author), "photo_action.ask_date"))
			return true
		}
		return false
	}
	if _, err = m.a.pending.Resolve(action.ID, owner, true); err != nil {
		return false
	}
	defer func() { _ = m.a.pending.ScrubPhoto(action.ID) }()
	c.Fields.StartsAt = at.Format("2006-01-02 15:04")
	m.handlePhotoAction(ctx, owner, msg, m.a.userLang(author), c)
	return true
}
