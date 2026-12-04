package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/group"
)

func TestGroupGreetingWithoutName(t *testing.T) {
	prompt := groupSystemPrompt(group.Message{}, time.Unix(0, 0), "", "Астана")
	if !strings.Contains(prompt, "author's name is unknown; do not use a name in the greeting") || strings.Contains(prompt, "address the author by name: .") {
		t.Fatalf("unexpected prompt for unknown author: %s", prompt)
	}
}
