package app

import (
	"testing"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
)

func TestWithDocumentReplyContextMarksOnlyOwnDocumentLinks(t *testing.T) {
	a := &app{cfg: &config.Config{PublicURL: "https://ziz.example.kz"}}
	if got := a.withDocumentReplyContext("ещё такси", "https://ziz.example.kz/d/token123"); got != "ещё такси\n"+agent.DocumentReplyContext {
		t.Fatalf("document reply = %q", got)
	}
	if got := a.withDocumentReplyContext("ещё такси", "https://else.example/d/token123"); got != "ещё такси" {
		t.Fatalf("foreign link must not add context: %q", got)
	}
}
