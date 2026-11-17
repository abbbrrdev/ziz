package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/imessage"
)

const imessageRelayAlertTick = 15 * time.Second

// startIMessageRelayAlerts owns sparse operational notices for the separate
// Mac relay. Only Telegram operators receive them: a broken iMessage relay
// must never create another queued iMessage notification.
func (a *app) startIMessageRelayAlerts(ctx context.Context, r router, relay *imessage.RelayHub, wg *sync.WaitGroup) {
	if relay == nil || len(a.telegramOperators()) == 0 {
		return
	}
	monitor := imessage.NewRelayMonitor(relay, a.cfg.IMessageRelayAlertAfter, a.cfg.IMessageRelayAlertRepeat)
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(imessageRelayAlertTick)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				for _, alert := range monitor.Check(now) {
					a.notifyIMessageRelayAlert(ctx, r, alert)
				}
			}
		}
	}()
}

func (a *app) telegramOperators() []string {
	handles := []string{}
	for handle := range a.cfg.Operators {
		if strings.HasPrefix(handle, "tg:") {
			handles = append(handles, handle)
		}
	}
	sort.Strings(handles)
	return handles
}

func (a *app) notifyIMessageRelayAlert(ctx context.Context, r router, alert imessage.RelayAlert) {
	text := a.imessageRelayAlertText(alert)
	if text == "" {
		return
	}
	for _, operator := range a.telegramOperators() {
		if err := r.Send(ctx, operator, text); err != nil {
			a.log.Warn("imessage relay: notify operator", "to", operator, "err", err)
		}
	}
}

func (a *app) imessageRelayAlertText(alert imessage.RelayAlert) string {
	switch alert.Kind {
	case imessage.RelayAlertOffline:
		location := a.cfg.Location
		if location == nil {
			location = time.Local
		}
		when := alert.Since.In(location).Format("15:04")
		return fmt.Sprintf("⚠️ iMessage relay не отвечает с %s. В очереди %d сообщений. Проверь Мак: не спит ли, есть ли сеть, жив ли relay (launchctl), Full Disk Access.", when, alert.Queue)
	case imessage.RelayAlertRecovered:
		return fmt.Sprintf("✅ iMessage relay снова работает, отправлено %d из очереди.", alert.Sent)
	case imessage.RelayAlertChatDBAccessLost:
		return "⚠️ iMessage relay потерял Full Disk Access. На Маке: System Settings → Privacy & Security → Full Disk Access, включи для /Users/Shared/ziz/ziz; затем перезапусти relay через launchctl."
	default:
		return ""
	}
}
