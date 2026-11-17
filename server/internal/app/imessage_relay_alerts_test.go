package app

import (
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/imessage"
)

func TestIMessageRelayAlertTextAndTelegramOperatorFilter(t *testing.T) {
	a := &app{cfg: &config.Config{Location: time.FixedZone("test", 6*60*60), Operators: map[string]string{"tg:2": "Бек", "wa:one": "Не Telegram", "tg:1": "Аня"}}}
	if got := a.telegramOperators(); len(got) != 2 || got[0] != "tg:1" || got[1] != "tg:2" {
		t.Fatalf("telegram operators = %#v", got)
	}
	since := time.Date(2026, 11, 17, 10, 20, 0, 0, time.UTC)
	offline := a.imessageRelayAlertText(imessage.RelayAlert{Kind: imessage.RelayAlertOffline, Since: since, Queue: 3})
	if want := "iMessage relay не отвечает с 16:20. В очереди 3 сообщений."; !strings.Contains(offline, want) {
		t.Fatalf("offline text = %q", offline)
	}
	if got := a.imessageRelayAlertText(imessage.RelayAlert{Kind: imessage.RelayAlertRecovered, Sent: 2}); !strings.Contains(got, "снова работает, отправлено 2") {
		t.Fatalf("recovery text = %q", got)
	}
	if got := a.imessageRelayAlertText(imessage.RelayAlert{Kind: imessage.RelayAlertChatDBAccessLost}); !strings.Contains(got, "потерял Full Disk Access") || !strings.Contains(got, "launchctl") {
		t.Fatalf("FDA text = %q", got)
	}
}
