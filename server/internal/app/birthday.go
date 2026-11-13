package app

import (
	"context"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/people"
	"github.com/rauan/ziz/internal/store"
)

// startBirthdays starts only when ZIZ_BIRTHDAYS=on opened the people store.
// It is separate from startWatchers so the central server wiring stays small.
func (a *app) startBirthdays(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	if a.people == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.watchBirthdays(ctx, d)
	}()
}

func (a *app) watchBirthdays(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickBirthdays(ctx, d)
	}
}

// tickBirthdays sends 7-day/1-day birthday nudges through exactly the same
// quiet-hours, opt-out and daily limit gates as regular followups.
func (a *app) tickBirthdays(ctx context.Context, d *dispatcher) {
	if a.people == nil {
		return
	}
	now := a.now()
	local := now.In(a.cfg.Location)
	for _, reminder := range a.people.Due(local) {
		if !a.allowBirthdayNudge(reminder.Person.Owner, local) {
			continue
		}
		text, err := a.agent.BirthdayNudge(ctx, reminder)
		if err != nil {
			a.log.Warn("birthday: compose reminder", "owner", reminder.Person.Owner, "err", err)
			continue
		}
		if err := d.out.Send(ctx, reminder.Person.Owner, text); err != nil {
			a.log.Warn("birthday: send reminder", "owner", reminder.Person.Owner, "err", err)
			continue
		}
		lead := birthdayLead(reminder)
		if err := a.people.MarkReminded(reminder.Person.Owner, reminder.Person.Name, lead, reminder.BirthdayYear); err != nil {
			a.log.Warn("birthday: mark sent", "owner", reminder.Person.Owner, "person", reminder.Person.Name, "err", err)
			continue
		}
		if err := a.store.MarkProactiveSent(reminder.Person.Owner, local.Format(time.DateOnly)); err != nil {
			a.log.Warn("birthday: mark proactive sent", "owner", reminder.Person.Owner, "err", err)
		}
		if err := a.store.AppendHistory(reminder.Person.Owner, store.Turn{Role: "assistant", Text: text, At: now}); err != nil {
			a.log.Warn("birthday: save sent reminder", "owner", reminder.Person.Owner, "err", err)
		}
	}
}

func (a *app) allowBirthdayNudge(owner string, local time.Time) bool {
	u := a.store.User(owner, 0)
	if !u.ProactiveEnabled() || mail.QuietHours(local) {
		return false
	}
	return a.store.AllowProactive(owner, local.Format(time.DateOnly), a.cfg.ProactiveMaxDay)
}

func birthdayLead(reminder people.Reminder) int {
	if reminder.Days <= 1 {
		return 1
	}
	return 7
}
