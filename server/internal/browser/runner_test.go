package browser

import (
	"context"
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
