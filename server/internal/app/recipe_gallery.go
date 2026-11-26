package app

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/web"
)

type recipeCatalogPage struct {
	Title, Description, Canonical, Search, Category, Sort string
	Categories                                            []string
	Recipes                                               []recipeCatalogCard
}

type recipeCatalogCard struct {
	Title, Description, Schedule, Category, Author string
	Installs                                       int
	Telegram, WhatsApp, ReportPath                 string
}

var recipeCatalogTemplate = template.Must(template.New("recipe-catalog").Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}}</title><meta name="description" content="{{.Description}}">
<meta property="og:type" content="website"><meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}"><meta property="og:url" content="{{.Canonical}}">
<style>body{font-family:-apple-system,system-ui,sans-serif;max-width:960px;margin:40px auto;padding:0 16px;line-height:1.45;color:#1e293b}header{margin-bottom:24px}.filters{display:flex;gap:8px;flex-wrap:wrap;margin:12px 0 24px}.filters a,.button{border:1px solid #cbd5e1;border-radius:999px;padding:7px 11px;text-decoration:none;color:inherit;background:white}.filters a.active{background:#0f766e;color:white;border-color:#0f766e}.cards{display:grid;gap:14px;grid-template-columns:repeat(auto-fit,minmax(260px,1fr))}.card{border:1px solid #dbe3ea;border-radius:14px;padding:18px;display:flex;flex-direction:column;gap:10px}.meta{color:#475569;font-size:.9em}.actions{display:flex;gap:8px;flex-wrap:wrap;margin-top:auto}.actions a{background:#0f766e;color:white;border-radius:8px;padding:8px 10px;text-decoration:none}.actions a:last-of-type{background:#15803d}.report{border:0;background:none;color:#64748b;text-decoration:underline;padding:0;cursor:pointer;font:inherit}input{font:inherit;padding:8px;border:1px solid #cbd5e1;border-radius:8px;width:min(360px,100%)}button{font:inherit}</style></head>
<body><header><h1>Рецепты Ziz</h1><p>{{.Description}}</p><form method="get"><input name="q" value="{{.Search}}" placeholder="Поиск по названию"><input type="hidden" name="category" value="{{.Category}}"><button class="button">Найти</button></form></header>
<nav class="filters"><a href="/recipes?sort={{.Sort}}" {{if eq .Category ""}}class="active"{{end}}>Все</a>{{range .Categories}}<a href="/recipes?category={{.}}&sort={{$.Sort}}" {{if eq $.Category .}}class="active"{{end}}>{{.}}</a>{{end}}<a href="/recipes?sort=popular" {{if eq .Sort "popular"}}class="active"{{end}}>Популярные</a><a href="/recipes?sort=new" {{if eq .Sort "new"}}class="active"{{end}}>Новые</a></nav>
<main class="cards">{{range .Recipes}}<article class="card"><div class="meta">{{.Category}} · от {{.Author}}</div><h2>{{.Title}}</h2><p>{{.Description}}</p><div class="meta">{{.Schedule}} · подключили {{.Installs}}</div><div class="actions"><a href="{{.Telegram}}">Подключить в Telegram</a><a href="{{.WhatsApp}}">Подключить в WhatsApp</a><form method="post" action="{{.ReportPath}}"><button class="report">Пожаловаться</button></form></div></article>{{else}}<p>Пока ничего не нашлось. Попробуй другую категорию или запрос.</p>{{end}}</main></body></html>`))

func (a *app) handleRecipeCatalog(w http.ResponseWriter, r *http.Request) {
	if a.recipes == nil {
		web.WriteHTML(w, http.StatusNotFound, "ru", "Каталог недоступен", "<p>Каталог рецептов выключен.</p>")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	sort := strings.TrimSpace(r.URL.Query().Get("sort"))
	if sort != "new" {
		sort = "popular"
	}
	items := a.recipes.Catalog(q, category, sort)
	page := recipeCatalogPage{
		Title: "Рецепты Ziz", Description: "Готовые безопасные автоматизации: подключи в один тап и настрой под себя.",
		Search: q, Category: category, Sort: sort, Categories: recipe.Categories,
	}
	if a.web != nil {
		page.Canonical = a.web.URL("/recipes")
	}
	for _, item := range items {
		page.Recipes = append(page.Recipes, recipeCatalogCard{
			Title: item.Title, Description: item.Instruction, Schedule: recipeSchedule(item.Trigger), Category: item.Category,
			Author: item.AuthorDisplay, Installs: item.Installs, Telegram: a.recipeTelegramLink(item.ShareCode),
			WhatsApp: "https://wa.me/?text=" + url.QueryEscape("рецепт "+item.ShareCode), ReportPath: "/recipes/" + url.PathEscape(item.ShareCode) + "/report",
		})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := recipeCatalogTemplate.Execute(w, page); err != nil {
		a.log.Error("recipe gallery: render", "err", err)
	}
}

func (a *app) recipeTelegramLink(code string) string {
	if a.telegramBot != "" {
		return "https://t.me/" + url.PathEscape(a.telegramBot) + "?start=" + url.QueryEscape("recipe_"+code)
	}
	share := "/r/" + url.PathEscape(code)
	if a.web != nil {
		share = a.web.URL(share)
	}
	return "https://t.me/share/url?url=" + url.QueryEscape(share) + "&text=" + url.QueryEscape("Рецепт "+code)
}

func recipeSchedule(t recipe.Trigger) string {
	if t.Kind == "event" {
		return "По событию"
	}
	switch t.Every {
	case "daily":
		return fmt.Sprintf("Каждый день в %02d:%02d", t.Hour, t.Minute)
	case "weekly":
		day := "раз в неделю"
		if len(t.Weekdays) == 1 && t.Weekdays[0] >= 0 && t.Weekdays[0] <= 6 {
			day = []string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}[t.Weekdays[0]]
		}
		return fmt.Sprintf("%s в %02d:%02d", day, t.Hour, t.Minute)
	case "hourly":
		return "Каждые " + strconv.Itoa(t.Hours) + " ч."
	}
	return "По расписанию"
}

func (a *app) sendRecipeForModeration(ctx context.Context, r router, item recipe.Recipe) {
	if a.cfg.OperatorChat == "" || len(a.cfg.Operators) == 0 {
		a.log.Warn("recipe gallery: no operators for moderation", "id", item.ID)
		return
	}
	text := fmt.Sprintf("🆕 Рецепт на модерации #%s\n%s\nКатегория: %s\nАвтор: %s\n\n%s", item.ID, item.Title, item.Category, item.AuthorDisplay, item.Instruction)
	if chat, ok := strings.CutPrefix(a.cfg.OperatorChat, "tg:"); ok && r.tg != nil {
		if chatID, err := strconv.ParseInt(chat, 10, 64); err == nil {
			if err := r.tg.SendCard(ctx, chatID, text, [][]telegram.InlineButton{{
				{Text: "✅ Одобрить", Data: "recipe_approve:" + item.ID},
				{Text: "✖️ Отклонить", Data: "recipe_reject:" + item.ID},
			}}); err != nil {
				a.log.Warn("recipe gallery: notify operators", "id", item.ID, "err", err)
			}
			return
		}
	}
	if err := r.Send(ctx, a.cfg.OperatorChat, text); err != nil {
		a.log.Warn("recipe gallery: notify operators", "id", item.ID, "err", err)
	}
}

func (a *app) handleRecipeModeration(ctx context.Context, r router, operator, callbackID, data string) {
	if _, ok := a.cfg.Operators[operator]; !ok {
		if r.tg != nil {
			_ = r.tg.AnswerCallbackAlert(ctx, callbackID, "Нет доступа к модерации")
		}
		return
	}
	approve := strings.HasPrefix(data, "recipe_approve:")
	prefix := "recipe_reject:"
	if approve {
		prefix = "recipe_approve:"
	}
	id, ok := strings.CutPrefix(data, prefix)
	if !ok || id == "" || a.recipes == nil {
		return
	}
	item, err := a.recipes.Moderate(id, approve)
	if err != nil {
		if r.tg != nil {
			_ = r.tg.AnswerCallbackAlert(ctx, callbackID, "Не получилось: "+err.Error())
		}
		return
	}
	answer, ownerText := "Рецепт одобрен", "✅ Твой рецепт «"+item.Title+"» опубликован в каталоге."
	if !approve {
		answer, ownerText = "Рецепт отклонён", "Рецепт «"+item.Title+"» пока не прошёл модерацию."
	}
	if r.tg != nil {
		_ = r.tg.AnswerCallback(ctx, callbackID, answer)
	}
	_ = r.Send(ctx, item.Owner, ownerText)
}

func (a *app) handleRecipeReport(w http.ResponseWriter, req *http.Request, r router) {
	item, err := a.recipes.PublicByCode(req.PathValue("code"))
	if err != nil {
		web.WriteHTML(w, http.StatusNotFound, "ru", "Рецепт не найден", "<p>Эта карточка больше недоступна.</p>")
		return
	}
	if a.cfg.OperatorChat != "" {
		_ = r.Send(req.Context(), a.cfg.OperatorChat, "⚠️ Жалоба на рецепт «"+item.Title+"» ("+item.ShareCode+"). Проверьте его в каталоге.")
	}
	web.WriteHTML(w, http.StatusOK, "ru", "Спасибо", "<p>Жалоба отправлена на проверку.</p>")
}
