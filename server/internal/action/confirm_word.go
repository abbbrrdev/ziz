package action

import "strings"

// normalizeConfirmWord maps a free-text да/нет-style reply to the canonical
// payload a confirm card's two actions carry ("да"/"нет" — see
// ShowOptions/AskChoice's confirmShape), or "" if text isn't one of those
// words at all. ru/kk/en covers this product's languages (internal/i18n).
func normalizeConfirmWord(text string) string {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "да", "ok", "ок", "yes", "иә", "ия":
		return "да"
	case "нет", "no", "жоқ":
		return "нет"
	default:
		return ""
	}
}

// ResolveWord matches a literal да/нет-style reply against the most recent
// unanswered confirm-kind batch for this scope — the server-verified
// equivalent of a Telegram button tap for channels where a typed word is
// the only option (WhatsApp/iMessage personal chat, and a safety net
// anywhere else). Only confirm/button_confirm batches are eligible, so a
// stray "да" in an unrelated message never resolves a different kind of
// card (show_options, a numbered list). Matches by the action's own stored
// Payload, not position, since confirmShape may put "да" at either button
// index depending on how the model ordered them.
func (s *Store) ResolveWord(owner, group, author, text string) (Action, error) {
	word := normalizeConfirmWord(text)
	if word == "" {
		return Action{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var newest Batch
	for _, b := range s.disk.Batches {
		if b.Kind != "confirm" && b.Kind != "button_confirm" {
			continue
		}
		if b.Owner != owner || b.Group != group || (b.Author != "" && b.Author != author) {
			continue
		}
		if !now.Before(b.Expires) || !b.AnsweredAt.IsZero() {
			continue
		}
		if newest.ID == "" || b.Expires.After(newest.Expires) {
			newest = b
		}
	}
	if newest.ID == "" {
		return Action{}, ErrNotFound
	}
	for _, actID := range newest.Actions {
		if act, ok := s.disk.Actions[actID]; ok && act.Payload == word {
			return s.resolveLocked(actID, owner, group, author, now)
		}
	}
	return Action{}, ErrNotFound
}

// Cancel marks a batch answered without resolving any of its actions, so a
// later tap/reply on it reports the batch expired instead of still being
// live — used when a newer pending action (internal/pending) supersedes an
// older, still-unanswered confirmation card: the record itself is already
// marked superseded there, and this stops its card from working too.
func (s *Store) Cancel(batchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.disk.Batches[batchID]
	if !ok {
		return ErrNotFound
	}
	if b.AnsweredAt.IsZero() {
		b.AnsweredAt = s.now()
		s.disk.Batches[batchID] = b
	}
	return s.saveLocked()
}
