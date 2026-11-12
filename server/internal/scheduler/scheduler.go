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

// BriefingComposer writes the morning briefing text for one person (weather,
// air quality, exchange rates, today's reminders — all in Ziz's voice).
type BriefingComposer interface {
	Briefing(ctx context.Context, handle string) (string, error)
}

// skipBriefingAfter is how late a missed briefing time can be before the
// scheduler gives up on it for today (e.g. Ziz was offline all morning).
const skipBriefingAfter = 4 * time.Hour

type Scheduler struct {
	Store    *store.Store
	Sender   Sender
	Log      *slog.Logger
	Interval time.Duration
	// Loc is used to read people's local "HH:MM" briefing time; defaults to
	// time.Local if nil.
	Loc *time.Location
	// Briefing composes the morning briefing text; nil disables it.
	Briefing BriefingComposer
	// BriefingSender overrides Sender for morning briefings only — e.g. to
	// prefer a richer delivery (a live widget) and fall back to plain text
	// itself if that fails, so the briefing is still exactly one message.
	// Defaults to Sender when nil.
	BriefingSender Sender
	// OnSent lets the caller record the proactive message in the chat history.
	OnSent func(r store.Reminder)
	// OnBriefingSent is the same, for morning briefings.
	OnBriefingSent func(handle, text string)
}

func (s *Scheduler) briefingSender() Sender {
	if s.BriefingSender != nil {
		return s.BriefingSender
	}
	return s.Sender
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
	if s.Briefing != nil {
		s.tickBriefings(ctx, now)
	}
}

func (s *Scheduler) tickBriefings(ctx context.Context, now time.Time) {
	loc := s.Loc
	if loc == nil {
		loc = time.Local
	}
	local := now.In(loc)
	for _, d := range s.Store.DueBriefings(local) {
		today := local.Format(time.DateOnly)
		if d.Late > skipBriefingAfter {
			s.Log.Warn("briefing too late, skipping today", "handle", d.Handle, "late", d.Late)
			_ = s.Store.MarkBriefingSent(d.Handle, today)
			continue
		}
		text, err := s.Briefing.Briefing(ctx, d.Handle)
		if err != nil {
			s.Log.Error("compose briefing", "handle", d.Handle, "err", err)
			continue // retried next tick
		}
		if err := s.briefingSender().Send(ctx, d.Handle, text); err != nil {
			s.Log.Error("send briefing", "handle", d.Handle, "err", err)
			continue // retried next tick
		}
		if err := s.Store.MarkBriefingSent(d.Handle, today); err != nil {
			s.Log.Error("mark briefing sent", "handle", d.Handle, "err", err)
		}
		if s.OnBriefingSent != nil {
			s.OnBriefingSent(d.Handle, text)
		}
		s.Log.Info("briefing sent", "to", d.Handle)
	}
}
