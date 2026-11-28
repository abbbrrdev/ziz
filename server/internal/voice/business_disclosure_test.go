package voice

import (
	"strings"
	"testing"
	"time"
)

func TestBusinessInstructionsRequireAIDisclosure(t *testing.T) {
	prompt := instructions(Request{Business: "Кафе", OnBehalf: "Алия", Purpose: "столик"}, time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC))
	for _, required := range []string{"ИИ-ассистент Ziz", "по просьбе клиента Алия", "ИИ-помощник", "казахский", "Никогда не называй данных карт"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("missing instruction %q", required)
		}
	}
}

func TestBusinessCallDefaultDuration(t *testing.T) {
	if got := (&Service{}).callTimeout(); got != 3*time.Minute {
		t.Fatalf("default=%s", got)
	}
}
