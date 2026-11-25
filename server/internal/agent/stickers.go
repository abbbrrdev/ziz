package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// StickerResult is the only shape create_stickers ever shows the model —
// never the generated image bytes themselves.
type StickerResult struct {
	Count int `json:"count"`
	// TelegramLink is "t.me/addstickers/<name>" when the pack was created as
	// a real Telegram sticker set — empty on channels (WhatsApp, iMessage)
	// that received the stickers as plain image files instead.
	TelegramLink string `json:"telegram_link,omitempty"`
}

// StickerActions is implemented by internal/app's sticker manager. By the
// time Create returns, the pack has already been delivered to chat — same
// convention as DocsActions.Create.
type StickerActions interface {
	Create(ctx context.Context, owner, topic string, count int) (StickerResult, error)
}

func (a *Agent) SetStickerActions(actions StickerActions) {
	a.stickers = actions
	if _, exists := a.toolIndex["create_stickers"]; !exists {
		for _, t := range stickerTools() {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

var errNoStickers = errors.New("[internal note — do not quote, reply in the user's language] stickers are off (requires ZIZ_STICKERS=on)")

func stickerTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "create_stickers",
				Description: "Сделать стикерпак (6–12 картинок с разными эмоциями, один стиль, прозрачный фон) из короткого описания " +
					"персонажа или темы, например «кот в шапке-тымаке». В Telegram создаёт настоящий стикерсет и присылает ссылку " +
					"t.me/addstickers/...; в остальных каналах присылает картинки файлами. " +
					"Вежливо откажи и не вызывай инструмент, если тема — конкретная знаменитость, бренд или чужой узнаваемый персонаж " +
					"(Микки Маус, футболист, логотип и т.п.): предложи придумать что-то своё. Разрешены свои персонажи, животные, " +
					"эмоджи-стиль и абстрактные идеи. Только личные сообщения, не группы.",
				InputSchema: schema(`{"type":"object","required":["topic"],"properties":{
					"topic":{"type":"string","description":"короткое описание персонажа/темы, например «кот в шапке-тымаке»"},
					"count":{"type":"integer","description":"сколько стикеров, 6-12, по умолчанию 8","minimum":6,"maximum":12}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.stickers == nil {
					return nil, errNoStickers
				}
				if tc.group != nil {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] I make stickers only in direct messages")
				}
				var p struct {
					Topic string
					Count int
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				topic := strings.TrimSpace(p.Topic)
				if topic == "" {
					return nil, errors.New("topic is required")
				}
				if p.Count == 0 {
					p.Count = 8
				}
				return a.stickers.Create(ctx, tc.handle, topic, p.Count)
			},
		},
	}
}
