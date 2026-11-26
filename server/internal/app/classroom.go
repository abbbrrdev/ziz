package app

import (
	"context"
	"time"

	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
)

// classroomPoll is how often connected Classroom accounts are checked for
// new or moved deadlines. Coursework due dates don't change minute to
// minute, so this doesn't need to be as tight as mail polling.
const classroomPoll = time.Hour

// watchClassroom polls every connected Classroom account and schedules a
// day-before reminder (via the existing store.Reminder/scheduler mechanism —
// see serve.go's Scheduler) for each assignment that doesn't have one yet.
// a.classroomWatch dedups by assignment id + due date, so re-polling the
// same still-due assignment never creates a second reminder. The scheduler
// itself (not this poller) is what actually delivers the message later.
func (a *app) watchClassroom(ctx context.Context) {
	tick := time.NewTicker(classroomPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, handle := range a.google.Handles() {
			a.pollClassroom(ctx, handle)
		}
	}
}

func (a *app) pollClassroom(ctx context.Context, handle string) {
	if !a.google.HasScopes(handle, []string{google.ScopeClassroomCourses, google.ScopeClassroomCourseWorkMe}) {
		return
	}
	token, err := a.google.Token(ctx, handle)
	if err != nil {
		a.log.Warn("classroom: token", "handle", handle, "err", err)
		return
	}
	courses, err := a.classroom.ListCourses(ctx, token)
	if err != nil {
		a.log.Warn("classroom: list courses", "handle", handle, "err", err)
		return
	}
	now := a.now().In(a.cfg.Location)
	for _, course := range courses {
		work, err := a.classroom.ListCourseWork(ctx, token, course.ID, a.cfg.Location)
		if err != nil {
			a.log.Warn("classroom: list coursework", "handle", handle, "course", course.ID, "err", err)
			continue
		}
		for _, w := range work {
			a.scheduleClassroomReminder(handle, course.Name, w, now)
		}
	}
}

// scheduleClassroomReminder adds a day-before reminder for one assignment,
// unless it's already overdue or already scheduled for its current due date.
func (a *app) scheduleClassroomReminder(handle, courseName string, w classroom.Assignment, now time.Time) {
	if w.DueAt == nil || w.DueAt.Before(now) {
		return
	}
	dueKey := w.DueAt.Format(time.DateOnly)
	if a.classroomWatch.Reminded(handle, w.ID, dueKey) {
		return
	}
	remindAt := w.DueAt.AddDate(0, 0, -1)
	if remindAt.Before(now) {
		remindAt = now.Add(2 * time.Minute) // deadline discovered less than a day out — still worth a prompt reminder
	}
	// This reminder is delivered straight by the scheduler (scheduler.go:
	// s.Sender.Send(ctx, r.Handle, r.Text)), never through the model — so,
	// unlike a model-composed set_reminder text, it must be translated now,
	// at creation time, not left for delivery to somehow localize later.
	lang := a.userLang(handle)
	text := i18n.T(lang, "classroom.assignment_due", w.Title, courseName, w.DueAt.Format("2 January 15:04"))
	if _, err := a.store.AddReminder(handle, remindAt, text); err != nil {
		a.log.Warn("classroom: add reminder", "handle", handle, "assignment", w.ID, "err", err)
		return
	}
	if err := a.classroomWatch.MarkReminded(handle, w.ID, dueKey); err != nil {
		a.log.Warn("classroom: mark reminded", "handle", handle, "assignment", w.ID, "err", err)
	}
}
