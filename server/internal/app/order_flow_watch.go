package app

import (
	"context"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/store"
)

// watch reminds a silent venue once after 30 minutes in its working hours
// and, after 60 more, tells the chat and offers a call or another branch.
func (f *orderFlowManager) watch(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		f.tick(ctx)
	}
}

func (f *orderFlowManager) tick(ctx context.Context) {
	now := f.a.now()
	for _, o := range f.store.WaitingVenue() {
		switch orderflow.Silence(o, now) {
		case orderflow.SilenceRemind:
			f.mu.Lock()
			if _, err := f.a.outreach.Reply(ctx, o.Chat, o.ThreadID, o.ReminderText()); err != nil {
				f.a.log.Warn("order flow: remind venue", "order", o.ID, "err", err)
			} else {
				_, _ = f.store.Update(o.ID, func(o *orderflow.Order) error {
					o.Reminded, o.LastZizAt, o.ZizCount = true, now, o.ZizCount+1
					return nil
				})
			}
			f.mu.Unlock()
		case orderflow.SilenceEscalate:
			o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.Status = orderflow.Silent; return nil })
			if err != nil {
				continue
			}
			f.offerSilent(ctx, o)
		}
	}
}

func (f *orderFlowManager) offerSilent(ctx context.Context, o orderflow.Order) {
	text := o.SilentText(f.a.cfg.Location)
	items := []rich.Option{
		{Title: "📞 Позвонить", Choice: fmt.Sprintf("order_silent:%s:call", o.ID)},
		{Title: "Другая точка", Choice: fmt.Sprintf("order_silent:%s:branch", o.ID)},
		{Title: "Подождать", Choice: fmt.Sprintf("order_silent:%s:wait", o.ID)},
	}
	if _, err := f.a.confirm.rich.showOptions(ctx, o.Chat, orderFlowCtx{o}.groupMessage(), rich.Options{Title: trimRunes(text, 160), Items: items}, "button_order_silent"); err != nil {
		f.say(ctx, o.Chat, text)
		return
	}
	_ = f.a.store.AppendHistory(o.Chat, store.Turn{Role: "assistant", Text: text, At: f.a.now()})
}
