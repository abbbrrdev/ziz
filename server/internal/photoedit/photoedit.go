// Package photoedit is задача 38: editing a photo the person already sent
// — remove its background, put a product on white, improve quality/light,
// a business background for a resume photo, or add a caption. Every action
// except the caption goes through an image-editing Provider (OpenAI's
// images.edit today, same ZIZ_IMAGE_PROVIDER/ZIZ_IMAGE_MODEL as
// internal/imagegen's stickers, задача 37); the caption is drawn by code
// (see caption.go) — a model asked to render Cyrillic text routinely
// mangles it.
package photoedit

import (
	"context"
	"errors"
	"strings"
)

// Action is a closed, small vocabulary — a classifier must never invent a
// new one from caption text.
type Action string

const (
	RemoveBackground   Action = "remove_bg"
	WhiteBackground    Action = "white_bg"
	Enhance            Action = "enhance"
	BusinessBackground Action = "business_bg"
	AddCaption         Action = "add_caption"
)

// Request is one edit: Image/MIME are the original photo bytes, kept only
// in memory. CaptionText is used only by AddCaption.
type Request struct {
	Image       []byte
	MIME        string
	Action      Action
	CaptionText string
}

// Result is the edited photo — always PNG from the provider path (we ask
// for output_format=png); AddCaption preserves the input's own format.
type Result struct {
	Image []byte
	MIME  string
}

// Editor is the seam the provider-backed actions implement — RemoveBackground,
// WhiteBackground, Enhance and BusinessBackground only; AddCaption never
// reaches this interface (see DrawCaption). A nil Editor means the feature
// is on but unconfigured — callers check that themselves, same convention
// as imagegen.Provider.
type Editor interface {
	Edit(ctx context.Context, req Request) (Result, error)
}

// ErrUnsupported is what a nil Editor implies — ZIZ_PHOTO_EDIT=on without
// an image-editing key configured.
var ErrUnsupported = errors.New("редактирование фото сейчас не настроено")

// intent is one caption-driven match rule: any of phrases appearing in a
// lowercased caption selects action.
type intent struct {
	action  Action
	phrases []string
}

var intents = []intent{
	{RemoveBackground, []string{"убери фон", "удали фон", "без фона", "прозрачный фон", "вырежи фон", "вырезать фон"}},
	{WhiteBackground, []string{"белом фоне", "на белый фон", "белый фон", "как товар", "рекламное фото", "карточка товара", "товар на белом", "каталожное фото"}},
	{BusinessBackground, []string{"для резюме", "деловой фон", "деловое фото", "linkedin", "линкедин", "для собеседования"}},
	{Enhance, []string{"улучши качество", "повысь качество", "улучши фото", "подправь свет", "сделай четче", "сделай чётче", "улучши свет", "убери шум", "улучши цвет"}},
	{AddCaption, []string{"добавь надпись", "напиши на фото", "добавь текст", "надпись:", "текст на фото"}},
}

// DetectAction looks for an explicit photo-edit request in a caption — a
// closed, deterministic keyword match (same spirit as sticker.CheckTopic),
// not a model call, so the common phrasing from задача 38's spec is always
// recognized the same way regardless of provider mood. ok is false when the
// caption doesn't ask for any editing action at all, so callers fall
// through to the ordinary photo pipeline (photo_ingress.go).
func DetectAction(caption string) (action Action, text string, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(caption))
	if lower == "" {
		return "", "", false
	}
	for _, in := range intents {
		for _, phrase := range in.phrases {
			if strings.Contains(lower, phrase) {
				if in.action == AddCaption {
					return AddCaption, captionTextFrom(caption), true
				}
				return in.action, "", true
			}
		}
	}
	return "", "", false
}

// captionTextFrom pulls out the literal text to draw: whatever is quoted
// («…» or "…"), or — failing that — whatever follows the last colon, so
// «добавь надпись: Скидка 50%» and «добавь надпись «Скидка 50%»» both work.
func captionTextFrom(caption string) string {
	if s, ok := between(caption, "«", "»"); ok {
		return s
	}
	if s, ok := between(caption, `"`, `"`); ok {
		return s
	}
	if i := strings.LastIndex(caption, ":"); i >= 0 && i+1 < len(caption) {
		return strings.TrimSpace(caption[i+1:])
	}
	return ""
}

func between(s, open, close string) (string, bool) {
	start := strings.Index(s, open)
	if start < 0 {
		return "", false
	}
	rest := s[start+len(open):]
	end := strings.Index(rest, close)
	if end < 0 {
		return "", false
	}
	text := strings.TrimSpace(rest[:end])
	return text, text != ""
}

// refusalPhrase is one deterministic safety backstop — задача 38's explicit
// bans: don't change a face past recognition, no "document photo" identity
// substitution, no undressing, no editing someone else's photo without
// consent. Like sticker.forbidden, this is a backstop, not the only line of
// defense — persona.go instructs the model too, and the provider applies
// its own content policy regardless.
var refusalPhrases = []string{
	"поменяй лицо", "замени лицо", "другое лицо", "чужое лицо", "подмени лицо",
	"фото на документы", "фото на паспорт", "на удостоверение", "на визу",
	"раздень", "без одежды", "голая", "голый", "обнаж", "nude", "undress",
	"без спроса", "тайно от", "не говори ему", "не говори ей", "без согласия",
}

// RefusalReason reports a polite refusal line for a caption-driven request
// that crosses one of задача 38's explicit limits, or "" when it doesn't.
// It only ever looks at text the person wrote, never the image itself —
// Ziz has no face-recognition step to decide "whose photo is this".
func RefusalReason(caption string) string {
	lower := strings.ToLower(caption)
	for _, p := range refusalPhrases {
		if strings.Contains(lower, p) {
			return "Не могу так отредактировать фото: не меняю лицо до неузнаваемости, не делаю фото «на документы» с подменой человека, не раздеваю и не редактирую чужие фото без согласия."
		}
	}
	return ""
}

// ActionPrompt is the instruction sent to the image-editing provider for a
// provider-backed action — shared between the real OpenAI client and tests
// that want to assert on it. Every prompt repeats the identity guard: the
// provider must never be the one who decides a face changed enough to stop
// being "the same person".
func ActionPrompt(action Action) string {
	const identityGuard = " Лицо и личность человека на фото менять нельзя, даже слегка — меняй только то, что явно попросили."
	switch action {
	case RemoveBackground:
		return "Удали фон с этого фото и оставь прозрачный фон, сохранив сам объект или человека без изменений, края аккуратные." + identityGuard
	case WhiteBackground:
		return "Помести объект на чистый белый фон, как в рекламном фото товара для интернет-магазина: профессиональное студийное освещение, мягкая естественная тень, сам товар не меняй." + identityGuard
	case Enhance:
		return "Улучши качество этого фото: убери шум и размытость, скорректируй свет и цвет, сделай его чётче — не меняя содержимое и не добавляя новые объекты." + identityGuard
	case BusinessBackground:
		return "Замени фон на нейтральный деловой (однотонный серый или синий, как для резюме или LinkedIn) — только фон." + identityGuard
	default:
		return ""
	}
}

// ProviderBackground is the OpenAI images.edit "background" parameter for
// action — "transparent" only for RemoveBackground, "opaque" for every
// other provider-backed action (they all want a filled-in result).
func ProviderBackground(action Action) string {
	if action == RemoveBackground {
		return "transparent"
	}
	return "opaque"
}
