package app

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/web"
)

// watchRecipes evaluates lightweight schedules every minute. The recipe store
// makes this restart-safe and prevents a duplicate run within an hour.
func (a *app) watchRecipes(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickRecipes(ctx, d)
	}
}

func (a *app) tickRecipes(ctx context.Context, d *dispatcher) {
	if a.recipes == nil {
		return
	}
	now := a.now()
	for _, r := range a.recipes.Due(now, a.cfg.Location) {
		// Exact scheduled times are allowed during quiet hours; interval recipes
		// defer, just like proactive followups.
		if r.Trigger.Every == "hourly" && mail.QuietHours(now.In(a.cfg.Location)) {
			continue
		}
		reply, err := a.agent.Wake(ctx, r)
		finished, saveErr := a.recipes.Finish(r.ID, now, err)
		if saveErr != nil {
			a.log.Warn("recipe: save run", "id", r.ID, "err", saveErr)
		}
		if err != nil {
			a.log.Warn("recipe: wake", "id", r.ID, "err", err)
			if finished.Fails >= 3 && !finished.Enabled {
				_ = d.out.Send(ctx, r.Owner, i18n.T(a.userLang(r.Owner), "recipe.disabled_after_failures", r.Title))
			}
			continue
		}
		if reply == "" {
			continue
		}
		if err := d.out.Send(ctx, r.Owner, reply); err != nil {
			a.log.Warn("recipe: send", "id", r.ID, "err", err)
			continue
		}
		_ = a.store.AppendHistory(r.Owner, store.Turn{Role: "assistant", Text: reply, At: now})
	}
}

// triggerRecipes wakes only matching event recipes. It is deliberately called
// from existing trusted event sources, never from arbitrary chat text.
func (a *app) triggerRecipes(ctx context.Context, d *dispatcher, owner, event, from, text string) {
	if a.recipes == nil {
		return
	}
	for _, r := range a.recipes.List(owner) {
		if !r.Enabled || r.Trigger.Kind != "event" || r.Trigger.Event != event {
			continue
		}
		if r.Trigger.From != "" && !strings.Contains(strings.ToLower(from), strings.ToLower(r.Trigger.From)) {
			continue
		}
		if r.Trigger.Contains != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(r.Trigger.Contains)) {
			continue
		}
		reply, err := a.agent.Wake(ctx, r)
		finished, _ := a.recipes.Finish(r.ID, a.now(), err)
		if err != nil {
			if finished.Fails >= 3 && !finished.Enabled {
				_ = d.out.Send(ctx, owner, i18n.T(a.userLang(owner), "recipe.disabled_after_failures", r.Title))
			}
			continue
		}
		if reply != "" {
			_ = d.out.Send(ctx, owner, reply)
		}
	}
}

func (a *app) handleRecipeShare(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		web.WriteHTML(w, http.StatusNotFound, "ru", "Рецепт не найден", "<p>Эта ссылка недоступна.</p>")
		return
	}
	x, err := a.recipes.ByCode(r.PathValue("code"))
	if err != nil {
		web.WriteHTML(w, http.StatusNotFound, "ru", "Рецепт не найден", "<p>Проверьте код ссылки.</p>")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	telegram := "https://t.me/share/url?url=" + url.QueryEscape(a.web.URL("/r/"+code)) + "&text=" + url.QueryEscape("Рецепт "+code)
	if a.telegramBot != "" {
		telegram = "https://t.me/" + url.PathEscape(a.telegramBot) + "?start=" + url.QueryEscape("recipe_"+code)
	}
	whatsapp := "https://wa.me/?text=" + url.QueryEscape("Рецепт "+code)
	body := fmt.Sprintf("<p><strong>%s</strong></p><p>%s</p><p>Напишите своему Ziz: <code>рецепт %s</code>.</p><p><a href=\"%s\">Открыть в Telegram</a> · <a href=\"%s\">Открыть в WhatsApp</a></p>", html.EscapeString(x.Title), html.EscapeString(x.Instruction), html.EscapeString(code), telegram, whatsapp)
	web.WriteHTML(w, http.StatusOK, "ru", "Рецепт Ziz", body)
}
