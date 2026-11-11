package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/widget"
)

func widgetRef(chatID, messageID int64) string { return fmt.Sprintf("%d:%d", chatID, messageID) }

func parseWidgetRef(ref string) (chatID, messageID int64, ok bool) {
	chatStr, msgStr, found := strings.Cut(ref, ":")
	if !found {
		return 0, 0, false
	}
	var err1, err2 error
	chatID, err1 = strconv.ParseInt(chatStr, 10, 64)
	messageID, err2 = strconv.ParseInt(msgStr, 10, 64)
	return chatID, messageID, err1 == nil && err2 == nil
}

// syncTaskStatusWidget keeps a task's live status Widget current (task 14,
// used from advanceTask — the single place outreach replies, call results
// and scheduled checks already funnel through, per docs/tasks/10-long-tasks.md).
// The first call sends the widget and remembers the message via
// task.LinkWidget; later calls edit that same message in place rather than
// sending a new one each time. It's a best-effort nicety layered on top of
// the normal text reply, not a replacement for it — any failure here is
// just logged.
func (a *app) syncTaskStatusWidget(ctx context.Context, out sender, t task.Task) {
	if !a.cfg.TGWidgets || a.actions == nil || len(t.Plan) == 0 || !strings.HasPrefix(t.Owner, "tg:") {
		return
	}
	rt, ok := out.(router)
	if !ok || rt.tg == nil {
		return
	}
	chatID, err := telegramChatIDFromHandle(t.Owner)
	if err != nil {
		return
	}
	steps := make([]widget.StatusDataStep, len(t.Plan))
	reachedNow := false
	for i, s := range t.Plan {
		state := "next"
		switch {
		case s.Done:
			state = "done"
		case !reachedNow:
			state, reachedNow = "now", true
		}
		steps[i] = widget.StatusDataStep{Label: s.Text, State: state}
	}
	chatData, err := widget.StatusData{Title: t.Goal, Steps: steps}.Marshal()
	if err != nil {
		a.log.Warn("widget: status marshal", "task", t.ID, "err", err)
		return
	}
	for _, l := range t.Links {
		if l.Kind != task.LinkWidget {
			continue
		}
		wChat, wMsg, ok := parseWidgetRef(l.Ref)
		if !ok || wChat != chatID {
			continue
		}
		if err := rt.tg.EditWidgetData(ctx, wChat, wMsg, chatData, ""); err != nil {
			a.log.Warn("widget: status edit", "task", t.ID, "err", err)
		}
		return
	}
	html, err := widget.HTML(widget.Status)
	if err != nil {
		return
	}
	width, height := widget.Size(widget.Status, len(steps))
	messageID, err := rt.tg.SendWidget(ctx, chatID, html, width, height, chatData, "", false)
	if err != nil {
		a.log.Warn("widget: status send", "task", t.ID, "err", err)
		return
	}
	if err := a.tasks.AddLink(t.ID, task.LinkWidget, widgetRef(chatID, messageID)); err != nil {
		a.log.Warn("widget: status link", "task", t.ID, "err", err)
	}
}

// sendBriefingWidget sends the morning briefing as a Widget right after its
// text went out (scheduler.Scheduler.OnBriefingSent) — best-effort, since
// the text briefing already covers the no-data and non-Telegram cases.
func (a *app) sendBriefingWidget(ctx context.Context, r router, handle string) {
	if !a.cfg.TGWidgets || a.actions == nil || r.tg == nil || !strings.HasPrefix(handle, "tg:") {
		return
	}
	data, err := a.agent.BriefingWidget(ctx, handle)
	if err != nil {
		return
	}
	chatData, err := data.Marshal()
	if err != nil {
		a.log.Warn("widget: briefing marshal", "handle", handle, "err", err)
		return
	}
	chatID, err := telegramChatIDFromHandle(handle)
	if err != nil {
		return
	}
	html, err := widget.HTML(widget.Briefing)
	if err != nil {
		return
	}
	width, height := widget.Size(widget.Briefing, len(data.Sections))
	if _, err := r.tg.SendWidget(ctx, chatID, html, width, height, chatData, "", false); err != nil {
		a.log.Warn("widget: briefing send", "handle", handle, "err", err)
	}
}
