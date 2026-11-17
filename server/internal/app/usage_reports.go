package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/usage"
)

func recorderNow() time.Time { return time.Now() }

// handleUsageCommand is intentionally separate from ticket routing: all
// listed operators may ask in a private Telegram chat as well as the group.
func (a *app) handleUsageCommand(ctx context.Context, r router, operator, text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	command := ""
	if len(fields) > 0 {
		command, _, _ = strings.Cut(strings.ToLower(fields[0]), "@")
	}
	if command != "/usage" {
		return false
	}
	if _, ok := a.cfg.Operators[operator]; !ok {
		a.log.Warn("usage: unauthorized operator command", "from", operator)
		return true
	}
	days := 7
	if len(fields) > 1 {
		if _, err := fmt.Sscanf(fields[1], "%d", &days); err != nil || days < 1 || days > 365 {
			_ = r.Send(ctx, operator, "Используй: /usage или /usage 30")
			return true
		}
	}
	report, err := a.usage.Summary(days, a.now())
	if err != nil {
		a.log.Warn("usage: operator report", "err", err)
		_ = r.Send(ctx, operator, "Не смог собрать сводку расходов. Посмотри логи.")
		return true
	}
	_ = r.Send(ctx, operator, report.ShortString())
	return true
}

// startUsageReports owns both optional scheduled summaries and the alert
// callback, leaving serve.go as wiring only.
func (a *app) startUsageReports(ctx context.Context, r router, wg *sync.WaitGroup) {
	if a.usage == nil || !a.cfg.Usage || len(a.cfg.Operators) == 0 {
		return
	}
	a.usage.SetLimitAlert(func(_ usage.Event, total float64) {
		go a.notifyUsage(context.Background(), r, fmt.Sprintf("⚠️ Расходы Ziz за сегодня превысили лимит $%.2f: сейчас $%.4f.", a.cfg.UsageDailyLimitUSD, total))
	})
	if strings.EqualFold(a.cfg.UsageDailyReport, "off") {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				local := now.In(a.cfg.Location)
				if local.Format("15:04") != a.cfg.UsageDailyReport || local.Format(time.DateOnly) == last {
					continue
				}
				last = local.Format(time.DateOnly)
				report, err := a.usage.Summary(1, local)
				if err != nil {
					a.log.Warn("usage: daily report", "err", err)
					continue
				}
				a.notifyUsage(ctx, r, "Ежедневная сводка\n"+report.ShortString())
			}
		}
	}()
}

func (a *app) notifyUsage(ctx context.Context, r router, text string) {
	handles := make([]string, 0, len(a.cfg.Operators))
	for handle := range a.cfg.Operators {
		handles = append(handles, handle)
	}
	sort.Strings(handles)
	for _, handle := range handles {
		if err := r.Send(ctx, handle, text); err != nil {
			a.log.Warn("usage: notify operator", "to", handle, "err", err)
		}
	}
}
