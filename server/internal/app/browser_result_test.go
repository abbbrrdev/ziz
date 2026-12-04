package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/browserbase"
)

func TestGroupBrowserFailureReturnsToGroup(t *testing.T) {
	var recipients, messages []string
	err := deliverBrowserbaseOutcome(context.Background(), browserbase.Outcome{Owner: "wa:author", GroupID: "wag:group@g.us", Err: errors.New("secret internal failure")}, func(_ context.Context, to, text string) error {
		recipients = append(recipients, to)
		messages = append(messages, text)
		return nil
	})
	if err != nil || len(recipients) != 1 || recipients[0] != "wag:group@g.us" || strings.Contains(messages[0], "secret") || !strings.Contains(messages[0], "Не получилось") {
		t.Fatalf("recipients=%v messages=%v err=%v", recipients, messages, err)
	}
}
