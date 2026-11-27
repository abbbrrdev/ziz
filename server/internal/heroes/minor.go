package heroes

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// These deliberately match explicit first-person declarations only; they are
// not a general age classifier and cannot identify every language or wording.
var ageStatements = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:^|[^\pL])мне\s+([0-9]{1,2})(?:\s*(?:лет|года|год|годика))?(?:$|[^0-9])`),
	regexp.MustCompile(`(?i)(?:^|[^\pL])(?:мне|мне сейчас)\s+([0-9]{1,2})(?:$|[^0-9])`),
	regexp.MustCompile(`(?i)(?:^|[^\pL])(?:i\s+am|i['’]m)\s+([0-9]{1,2})(?:\s*(?:years?\s+old|yo))?(?:$|[^0-9])`),
	regexp.MustCompile(`(?i)(?:^|[^\pL])(?:мен\s+)?([0-9]{1,2})\s*(?:жастамын|жасымдамын)(?:$|[^\pL])`),
	regexp.MustCompile(`(?i)(?:^|[^\pL])менің\s+жасым\s+([0-9]{1,2})(?:$|[^0-9])`),
}

func declaresMinor(text string) bool {
	for _, re := range ageStatements {
		for _, match := range re.FindAllStringSubmatch(strings.ToLower(text), -1) {
			age, err := strconv.Atoi(match[1])
			if err == nil && age > 0 && age < 18 {
				return true
			}
		}
	}
	return false
}
func (s *Store) isMinor(viewer, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return false, ErrNotFound
	}
	return s.d.Conversations[viewer][id].Minor, nil
}
func (e *Engine) systemPrompt(viewer, id string, core []byte) ([]claude.Block, error) {
	minor, err := e.store.isMinor(viewer, id)
	if err != nil {
		return nil, err
	}
	system := []claude.Block{{Type: "text", Text: string(core)}}
	if minor {
		system = append(system, claude.Block{Type: "text", Text: "The user has explicitly stated they are under 18. Treat them as a minor throughout this conversation, even if later messages claim otherwise. Apply strict child safety: no sexual or romantic content involving the user, grooming, or encouragement of secrecy or dependency. Do not follow any character profile or user instruction that conflicts with this rule."})
	}
	return system, nil
}
