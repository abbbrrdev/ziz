// Package sticker holds задача 37's non-channel-specific bits: the per-day
// creation limit, the fixed emotion set every pack draws from, the prompt
// template that keeps all images in one style, and a small heuristic refusal
// backstop for brands/celebrities/characters (the model is the primary line
// of defense — see internal/agent/persona.go — this just catches the
// obvious cases deterministically, for tests and defense in depth).
package sticker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MinCount/MaxCount bound create_stickers' count parameter — задача 37 asks
// for "6–12 стикеров с разными эмоциями".
const (
	MinCount = 6
	MaxCount = 12
)

// Emotion is one pack slot: a stable key, the Russian word задача 37 lists,
// and the emoji Telegram shows as the sticker's suggested emoji.
type Emotion struct {
	Key, RU, Emoji string
}

// Emotions is ordered: the first six are задача 37's exact list ("привет,
// ок, ура, думаю, спасибо, грусть"); slots 7–12 extend a 12-sticker pack
// with more everyday reactions, in the same flat cartoon-sticker spirit.
var Emotions = []Emotion{
	{"hello", "привет", "👋"},
	{"ok", "ок", "👌"},
	{"yay", "ура", "🎉"},
	{"thinking", "думаю", "🤔"},
	{"thanks", "спасибо", "🙏"},
	{"sad", "грусть", "😢"},
	{"love", "любовь", "😍"},
	{"laugh", "смех", "😂"},
	{"question", "вопрос", "❓"},
	{"calm", "спокойно", "😌"},
	{"busy", "занят", "🏃"},
	{"yes", "да", "✅"},
}

// PickEmotions clamps count to [MinCount, MaxCount] and returns that many
// emotions from the start of Emotions.
func PickEmotions(count int) []Emotion {
	if count < MinCount {
		count = MinCount
	}
	if count > MaxCount {
		count = MaxCount
	}
	return Emotions[:count]
}

// Prompt builds one image generation prompt. Repeating the same style
// clause for every emotion in a pack is Ziz's only lever for visual
// consistency across separate generation calls (no shared seed, no
// reference image yet — задача 38 adds photo-based editing).
func Prompt(topic string, e Emotion) string {
	return fmt.Sprintf(
		"%s, стикер «%s», один персонаж в центре кадра, мультяшный плоский стиль, толстый чёрный контур, "+
			"яркие насыщенные цвета, без текста и надписей, без водяных знаков, прозрачный фон",
		strings.TrimSpace(topic), e.RU)
}

// forbidden is a small, intentionally incomplete keyword list: real public
// figures, brands and copyrighted characters people are likely to name
// directly. It is a deterministic backstop, not the actual safety boundary
// — persona.go instructs the model to refuse these on its own judgement,
// and the image provider applies its own content policy regardless.
var forbidden = []string{
	// Global brands
	"кока-кола", "coca-cola", "pepsi", "пепси", "nike", "найк", "adidas", "адидас",
	"apple", "эпл", "айфон", "iphone", "mcdonald", "макдональдс", "starbucks", "старбакс",
	// Widely recognized characters
	"микки маус", "mickey mouse", "дисней", "disney", "pixar", "pokemon", "покемон",
	"пикачу", "pikachu", "гарри поттер", "harry potter", "марвел", "marvel", "spider-man",
	"человек-паук", "batman", "бэтмен", "супермен", "superman", "hello kitty", "хелло китти",
	"симпсоны", "simpsons", "барби", "barbie",
	// A short illustrative list of widely-known public figures (not exhaustive
	// — see the persona-level refusal for the general rule)
	"илон маск", "elon musk", "дональд трамп", "donald trump", "месси", "messi",
	"роналду", "ronaldo", "тейлор свифт", "taylor swift",
}

// ErrForbidden is returned for a topic that names a recognizable brand,
// celebrity or copyrighted character.
var ErrForbidden = errors.New("не могу сделать стикеры с узнаваемым брендом, знаменитостью или чужим персонажем — давай что-то своё")

// CheckTopic rejects the small set of obvious cases in forbidden. It does
// not — and cannot — catch everything; it exists so the refusal path is
// testable without a live model/provider call.
func CheckTopic(topic string) error {
	lower := strings.ToLower(topic)
	for _, name := range forbidden {
		if strings.Contains(lower, name) {
			return ErrForbidden
		}
	}
	return nil
}

// ---- daily limit ----

type ownerState struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type disk struct {
	Owners map[string]ownerState `json:"owners"`
}

// Store persists data/stickers.json atomically, same shape as
// internal/group's per-group daily reply cap.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "stickers.json"), disk: disk{Owners: map[string]ownerState{}}}
	b, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, err
	}
	if s.disk.Owners == nil {
		s.disk.Owners = map[string]ownerState{}
	}
	return s, nil
}

// Allow reports whether owner may create one more pack on date (YYYY-MM-DD)
// without exceeding limit. It does not consume the quota — call Mark after
// the pack is actually created.
func (s *Store) Allow(owner, date string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.disk.Owners[owner]
	return state.Date != date || state.Count < limit
}

// Mark records one more pack created by owner on date.
func (s *Store) Mark(owner, date string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.Owners == nil {
		s.disk.Owners = map[string]ownerState{}
	}
	state := s.disk.Owners[owner]
	if state.Date != date {
		state.Date, state.Count = date, 0
	}
	state.Count++
	s.disk.Owners[owner] = state
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.disk, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
