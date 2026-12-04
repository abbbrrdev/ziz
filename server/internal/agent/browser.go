package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/task"
)

func browserTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "web_task", Description: "В облачном браузере открыть сайт и выполнить задачу до оплаты или необратимого подтверждения. Обычное поле e-mail браузер заполнит сам, если у человека уже подключён Gmail; пароль, CAPTCHA, SMS и одноразовый код вводит человек. Перед оплатой остановись. Если Browserbase подготовил отправку формы/брони, он сам покажет карточку подтверждения с точным содержимым и продолжит сам после настоящего «Да» — вызов этого инструмента с confirmed=true от тебя самого ничего не делает, сервер проверяет нажатие независимо. Можно связать с делом через task_id.", InputSchema: schema(`{"type":"object","required":["instruction"],"properties":{"instruction":{"type":"string"},"site":{"type":"string","description":"сайт, например kino.kz"},"task_id":{"type":"string","description":"id долгого дела, если это его шаг"},"confirmed":{"type":"boolean","description":"не указывай сам — сервер сам продолжает после настоящего «Да»"},` + orderSchema + `}}`)}, run: runWebTask},
		{def: claude.Tool{Name: "web_task_stop", Description: "Остановить текущую задачу в облачном браузере.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.browser == nil {
				return nil, errors.New("[internal note — do not quote, reply in the user's language] cloud browser is not set up")
			}
			return map[string]bool{"stopped": a.browser.Stop(tc.handle)}, nil
		}},
	}
}

func runWebTask(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Instruction string          `json:"instruction"`
		Site        string          `json:"site"`
		TaskID      string          `json:"task_id"`
		Confirmed   bool            `json:"confirmed"`
		Order       json.RawMessage `json:"order"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.browser == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] cloud browser is turned off")
	}
	p.Instruction = strings.TrimSpace(p.Instruction)
	if p.Instruction == "" {
		return nil, errors.New("instruction is required")
	}
	p.Site = strings.TrimSpace(p.Site)
	if p.Site != "" {
		site := strings.TrimSpace(p.Site)
		if !strings.Contains(site, "://") {
			site = "https://" + site
		}
		u, err := url.Parse(site)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] site must be an http(s) address")
		}
		p.Site = u.String()
	}
	linkID := cmp.Or(p.TaskID, tc.taskID)
	if linkID != "" {
		if _, err := ownedTask(a, tc.handle, linkID); err != nil {
			return nil, err
		}
	}
	owner := tc.handle
	if tc.group != nil {
		owner = tc.author.ID
	}
	// tc.confirmed is true only via Agent.RunConfirmedTool, strictly after a
	// verified Да consumed the matching pending action exactly once
	// (confirm.go, docs/security-audit-2026-11.md #9) — p.Confirmed is
	// whatever the model's own call claims, which proves nothing by itself.
	// a.browser.Confirm is a second, independent check that Browserbase's
	// own paused session still agrees there's something to resume.
	if p.Confirmed && (!tc.confirmed || !a.browser.Confirm(owner, linkID)) {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] I don't see a verified confirmation for this action; ask the person again")
	}
	order := parseWebOrder(p.Order)
	hoursNote := ""
	if !p.Confirmed {
		var closed map[string]any
		if closed, hoursNote = orderHoursResult(order); closed != nil {
			return closed, nil
		}
	}
	if tc.group != nil {
		ctx = group.WithBrowserGroup(ctx, tc.group.GroupID)
	}
	id, err := a.browser.StartAt(ctx, owner, linkID, p.Instruction, p.Site, p.Confirmed)
	if err != nil {
		var active interface{ ExistingSessionID() string }
		if errors.As(err, &active) && active.ExistingSessionID() != "" {
			return map[string]any{
				"started":    false,
				"session_id": active.ExistingSessionID(),
				"note":       "[internal note — do not quote, reply in the user's language] cloud browser is already running a task; don't start a new one and wait for its result. You can only replace it via web_task_stop",
			}, nil
		}
		return nil, err
	}
	if linkID != "" && a.tasks != nil {
		if err := a.tasks.AddLink(linkID, task.LinkBrowser, id); err != nil {
			a.log.Warn("task: link browser", "task", linkID, "session", id, "err", err)
		}
	}
	if tc.group != nil && a.groups != nil {
		a.groups.LinkBrowser(*tc.group, id)
	}
	if order != nil && a.orderLinker != nil {
		a.orderLinker.LinkBrowserOrder(owner, tc.group, id, p.Site, *order)
	}
	res := map[string]any{"started": true, "session_id": id, "note": "[internal note — do not quote, reply in the user's language] cloud browser is working; tell the person I'll handle this and send the result"}
	if hoursNote != "" {
		res["hours_note"] = "[internal note — reply in the user's language] the venue's opening hours are unknown; tell the person: «" + hoursNote + "»"
	}
	return res, nil
}

func explicitYes(text string) bool {
	text = strings.TrimSpace(text)
	// A resolved confirm-card tap arrives wrapped as
	// "[Нажал «Да» в карточке «...»] да" (see app.resolvedMessage) — strip
	// the bracketed note so the "да" prefix check below still sees it as the
	// very first word, exactly like the person had typed just "да".
	if strings.HasPrefix(text, "[") {
		if _, rest, ok := strings.Cut(text, "] "); ok {
			text = rest
		}
	}
	text = strings.ToLower(strings.TrimSpace(text))
	for _, consent := range []string{"да", "подтверждаю", "можно", "согласен", "согласна"} {
		rest, ok := strings.CutPrefix(text, consent)
		if !ok || continuesWord(rest) || startsWithNegative(rest) {
			continue
		}
		return true
	}
	return false
}

func continuesWord(s string) bool {
	for _, r := range s {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	return false
}

func startsWithNegative(s string) bool {
	s = strings.TrimLeftFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",.;:!?…—–-", r)
	})
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) })
	return len(words) > 0 && (words[0] == "нет" || words[0] == "не" || len(words) > 1 && words[0] == "но" && words[1] == "не")
}
