package browser

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/desktop"
)

type recordingRunner struct {
	hands       desktop.Hands
	info        desktop.Info
	instruction string
}

func (r *recordingRunner) Run(_ context.Context, instruction string, h desktop.Hands, i desktop.Info) (string, error) {
	r.hands, r.info, r.instruction = h, i, instruction
	return "ok", nil
}

func TestRunnerUsesDesktopRunnerAndBrowserHands(t *testing.T) {
	base := &recordingRunner{}
	session := &Session{}
	got, err := (Runner{Runner: base, Session: session}).Run(context.Background(), "найди сайт")
	if err != nil || got != "ok" {
		t.Fatalf("Run=%q, %v", got, err)
	}
	protected, ok := base.hands.(*protectedHands)
	if !ok || protected.session != session || base.info.Name != "облачный браузер" || base.instruction != "найди сайт" {
		t.Fatalf("runner args: %#v %#v %q", base.hands, base.info, base.instruction)
	}
}

func TestRunnerKeepsKnownEmailOutOfModelInstruction(t *testing.T) {
	base := &recordingRunner{}
	_, err := (Runner{
		Runner: base, Session: &Session{}, LoginEmail: "me@example.com", Site: "https://kino.kz",
	}).Run(context.Background(), "войди в аккаунт")
	if err != nil {
		t.Fatal(err)
	}
	protected, ok := base.hands.(*protectedHands)
	if !ok || protected.loginEmail != "me@example.com" || protected.loginHost != "kino.kz" {
		t.Fatalf("protected hands = %#v", base.hands)
	}
	if strings.Contains(base.instruction, "me@example.com") || !strings.Contains(base.instruction, "сам подставит") {
		t.Fatalf("model instruction leaks or misses email handling: %q", base.instruction)
	}
}
