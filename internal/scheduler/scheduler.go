// Package scheduler delivers Ziz's proactive messages (reminders, check-ins)
// when their time comes.
package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/rauan/ziz/internal/store"
)

type Sender interface {
	Send(ctx context.Context, to, text string) error
}

type Scheduler struct {
	Store    *store.Store
	Sender   Sender
	Log      *slog.Logger
	Interval time.Duration
	// OnSent lets the caller record the proactive message in the chat history.
	OnSent func(r store.Reminder)
}

func (s *Scheduler) Run(ctx context.Context) error {
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		s.tick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (s *Scheduler) tick(ctx context.Context, now time.Time) {
	for _, r := range s.Store.DueReminders(now) {
		if late := now.Sub(r.At); late > 6*time.Hour {
			s.Log.Warn("reminder too old, dropping", "id", r.ID, "late", late)
			_ = s.Store.MarkSent(r.ID)
			continue
		}
		if err := s.Sender.Send(ctx, r.Handle, r.Text); err != nil {
			s.Log.Error("send reminder", "id", r.ID, "err", err)
			continue // retried next tick
		}
		if err := s.Store.MarkSent(r.ID); err != nil {
			s.Log.Error("mark reminder", "id", r.ID, "err", err)
		}
		if s.OnSent != nil {
			s.OnSent(r)
		}
		s.Log.Info("reminder sent", "id", r.ID, "to", r.Handle)
	}
}
