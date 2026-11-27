package app

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/imagegen"
	"github.com/rauan/ziz/internal/sticker"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/usage"
)

// wireStickers opens data/stickers.json and, when ZIZ_STICKERS is on,
// registers create_stickers (задача 37). A missing image-provider key still
// turns the feature "on" so the tool exists and gives a clear refusal,
// rather than silently hiding create_stickers from the model.
func (a *app) wireStickers(r router) error {
	if !a.cfg.Stickers {
		return nil
	}
	store, err := sticker.Open(a.cfg.DataDir, a.cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("stickers: %w", err)
	}
	var provider imagegen.Provider
	model := a.cfg.ImageModel
	switch a.cfg.ImageProvider {
	case "openai":
		if c := imagegen.NewOpenAI(a.cfg.OpenAIKey, model); c != nil {
			provider = c
		} else {
			a.log.Warn("stickers: ZIZ_IMAGE_PROVIDER=openai but OPENAI_API_KEY is empty — create_stickers will refuse")
		}
	}
	a.agent.SetStickerActions(&stickerManager{a: a, r: r, store: store, provider: provider, model: model, perDay: a.cfg.StickersPerDay})
	return nil
}

// stickerManager implements agent.StickerActions (задача 37). It generates
// one image per emotion, downscales each to the 512×512 messengers require,
// and — like docManager — has already delivered the pack by the time
// Create returns: a real Telegram sticker set on "tg:" handles, plain PNG
// files everywhere else (see docs/architecture/stickers.md for why PNG, not
// WebP, on the non-Telegram path).
type stickerManager struct {
	a        *app
	r        router
	store    *sticker.Store
	provider imagegen.Provider
	model    string
	perDay   int
}

func (m *stickerManager) Create(ctx context.Context, owner, topic string, count int) (agent.StickerResult, error) {
	if m.provider == nil {
		return agent.StickerResult{}, imagegen.ErrUnsupported
	}
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return agent.StickerResult{}, errors.New("topic is required")
	}
	if err := sticker.CheckTopic(topic); err != nil {
		return agent.StickerResult{}, err
	}
	date := m.a.now().In(m.a.cfg.Location).Format(time.DateOnly)
	if !m.store.Allow(owner, date, m.perDay) {
		return agent.StickerResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] sticker pack daily limit reached (%d per day)", m.perDay)
	}

	emotions := sticker.PickEmotions(count)
	pngs, genErr := m.generate(ctx, topic, emotions)
	if len(pngs) > 0 {
		if err := m.store.Mark(owner, date); err != nil {
			m.a.log.Warn("stickers: mark daily limit", "owner", owner, "err", err)
		}
		if _, err := m.a.usage.RecordContext(usage.With(ctx, owner, usage.FeatureStickers),
			usage.Event{Provider: "openai", Model: m.model, Requests: int64(len(pngs))}); err != nil {
			m.a.log.Warn("stickers: record usage", "owner", owner, "err", err)
		}
	}
	if genErr != nil {
		return agent.StickerResult{}, genErr
	}

	result := agent.StickerResult{Count: len(pngs)}
	if chatID, ok := stickerTelegramChatID(owner); ok {
		link, err := m.deliverTelegram(ctx, chatID, topic, pngs, emotions)
		if err != nil {
			return agent.StickerResult{}, err
		}
		result.TelegramLink = link
		return result, nil
	}
	if err := m.deliverFiles(ctx, owner, pngs); err != nil {
		return agent.StickerResult{}, err
	}
	return result, nil
}

// generate stops at the first failed image rather than returning a
// half-matching set of pngs/emotions — callers still bill for whatever did
// generate before the failure.
func (m *stickerManager) generate(ctx context.Context, topic string, emotions []sticker.Emotion) ([][]byte, error) {
	pngs := make([][]byte, 0, len(emotions))
	for _, e := range emotions {
		img, err := m.provider.Generate(ctx, imagegen.Request{Prompt: sticker.Prompt(topic, e)})
		if err != nil {
			return pngs, fmt.Errorf("генерация стикера «%s»: %w", e.RU, err)
		}
		small, err := imagegen.ToSticker(img.PNG)
		if err != nil {
			return pngs, err
		}
		pngs = append(pngs, small)
	}
	return pngs, nil
}

// deliverTelegram uploads every sticker, opens the set with the first one,
// then adds the rest. A failure partway through addStickerToSet leaves a
// smaller-than-asked-for but working set rather than failing the whole
// pack — the person already paid for every generated image.
func (m *stickerManager) deliverTelegram(ctx context.Context, chatID int64, topic string, pngs [][]byte, emotions []sticker.Emotion) (string, error) {
	if m.r.tg == nil {
		return "", errors.New("telegram channel is not enabled")
	}
	fileIDs := make([]string, len(pngs))
	for i, png := range pngs {
		id, err := m.r.tg.UploadStickerFile(ctx, chatID, png)
		if err != nil {
			return "", fmt.Errorf("загрузка стикера %d: %w", i+1, err)
		}
		fileIDs[i] = id
	}
	name := stickerSetName(topic, m.a.telegramBot)
	first := telegram.InputSticker{Sticker: fileIDs[0], Format: "static", EmojiList: []string{emotions[0].Emoji}}
	if err := m.r.tg.CreateNewStickerSet(ctx, chatID, name, stickerSetTitle(topic), []telegram.InputSticker{first}); err != nil {
		return "", fmt.Errorf("создание стикерпака: %w", err)
	}
	for i := 1; i < len(fileIDs); i++ {
		s := telegram.InputSticker{Sticker: fileIDs[i], Format: "static", EmojiList: []string{emotions[i].Emoji}}
		if err := m.r.tg.AddStickerToSet(ctx, chatID, name, s); err != nil {
			m.a.log.Warn("stickers: add to set", "name", name, "index", i, "err", err)
		}
	}
	return "t.me/addstickers/" + name, nil
}

// deliverFiles is the non-Telegram path (WhatsApp, iMessage): each sticker
// goes out as its own PNG document, in order.
func (m *stickerManager) deliverFiles(ctx context.Context, owner string, pngs [][]byte) error {
	for i, png := range pngs {
		name := fmt.Sprintf("sticker_%d.png", i+1)
		if err := m.r.SendDocument(ctx, owner, name, png); err != nil {
			return fmt.Errorf("отправка стикера %d: %w", i+1, err)
		}
	}
	return nil
}

func stickerTelegramChatID(owner string) (int64, bool) {
	id, ok := strings.CutPrefix(owner, "tg:")
	if !ok {
		return 0, false
	}
	chatID, err := strconv.ParseInt(id, 10, 64)
	return chatID, err == nil
}

// stickerSetName builds a globally-unique, Telegram-legal set name: lower-
// case ASCII letters/digits/underscores, starting with a letter, ending in
// "_by_<botname>" as createNewStickerSet requires. Cyrillic topics (the
// common case) sanitize to empty, hence the "pack" fallback and random
// suffix — uniqueness, not readability, is the name's job; the human-
// readable title carries the real topic.
func stickerSetName(topic, botUsername string) string {
	slug := stickerSlug(topic)
	if slug == "" {
		slug = "pack"
	}
	name := fmt.Sprintf("%s_%s_by_%s", slug, randomSuffix(6), botUsername)
	if over := len(name) - 64; over > 0 {
		if len(slug) > over {
			slug = slug[:len(slug)-over]
		} else {
			slug = "p"
		}
		name = fmt.Sprintf("%s_%s_by_%s", slug, randomSuffix(6), botUsername)
	}
	return name
}

func stickerSlug(topic string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(topic) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ', r == '-', r == '_':
			b.WriteByte('_')
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug != "" && slug[0] >= '0' && slug[0] <= '9' {
		slug = "s" + slug
	}
	return slug
}

const suffixAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

func randomSuffix(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = suffixAlphabet[rand.IntN(len(suffixAlphabet))]
	}
	return string(b)
}

func stickerSetTitle(topic string) string {
	title := strings.TrimSpace(topic)
	if title == "" {
		title = "Стикеры"
	}
	r := []rune(title)
	if len(r) > 64 {
		r = r[:64]
	}
	return string(r)
}
