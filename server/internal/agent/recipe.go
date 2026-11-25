package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/recipe"
)

var errNoRecipes = errors.New("[internal note — do not quote, reply in the user's language] automations aren't set up on the server")

func recipeTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "create_recipe", Description: "Создать выключенную автоматизацию по явной просьбе. Сам сформулируй короткие title и instruction и trigger. Сначала покажи человеку итог и включай отдельным toggle_recipe только после явного «да». Рецепт никогда сам не отправляет письма, не пишет/не звонит заведениям и не покупает: он может только предложить это человеку.", InputSchema: schema(`{"type":"object","required":["title","instruction","trigger"],"properties":{"title":{"type":"string"},"instruction":{"type":"string"},"trigger":{"type":"object","required":["kind"],"properties":{"kind":{"type":"string","enum":["schedule","event"]},"every":{"type":"string","enum":["daily","weekly","hourly"]},"hour":{"type":"integer"},"minute":{"type":"integer"},"weekdays":{"type":"array","items":{"type":"integer"}},"hours":{"type":"integer"},"event":{"type":"string","enum":["new_email","outreach_reply","reminder"]},"from":{"type":"string"},"contains":{"type":"string"}}}}}`)}, run: runRecipeCreate},
		{def: claude.Tool{Name: "list_recipes", Description: "Показать мои автоматизации.", InputSchema: schema(`{"type":"object","properties":{}}`)}, run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
			if a.recipes == nil {
				return nil, errNoRecipes
			}
			return a.recipes.List(tc.handle), nil
		}},
		{def: claude.Tool{Name: "toggle_recipe", Description: "Включить или выключить мою автоматизацию. Включай только после явного подтверждения человека.", InputSchema: schema(`{"type":"object","required":["id","enabled"],"properties":{"id":{"type":"string"},"enabled":{"type":"boolean"}}}`)}, run: runRecipeToggle},
		{def: claude.Tool{Name: "delete_recipe", Description: "Удалить мою автоматизацию по явной просьбе.", InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)}, run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
			var p struct{ ID string }
			if e := json.Unmarshal(in, &p); e != nil {
				return nil, e
			}
			if a.recipes == nil {
				return nil, errNoRecipes
			}
			return map[string]string{"deleted": p.ID}, a.recipes.Delete(tc.handle, p.ID)
		}},
		{def: claude.Tool{Name: "update_recipe", Description: "Изменить заголовок, инструкцию или триггер моей автоматизации.", InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"title":{"type":"string"},"instruction":{"type":"string"},"trigger":{"type":"object","properties":{"kind":{"type":"string"},"every":{"type":"string"},"hour":{"type":"integer"},"minute":{"type":"integer"},"weekdays":{"type":"array","items":{"type":"integer"}},"hours":{"type":"integer"},"event":{"type":"string"},"from":{"type":"string"},"contains":{"type":"string"}}}}}`)}, run: runRecipeUpdate},
		{def: claude.Tool{Name: "share_recipe", Description: "Создать код и публичную ссылку на мой рецепт. Код можно передать другу; автор и история запусков не раскрываются.", InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)}, run: runRecipeShare},
		{def: claude.Tool{Name: "import_recipe", Description: "Подключить рецепт по коду. Сначала покажи человеку полный шаблон и попроси явное «да»; только тогда подключай. Одобренный рецепт из каталога включается после этого «да», обычный личный share-рецепт остаётся выключенным.", InputSchema: schema(`{"type":"object","required":["code"],"properties":{"code":{"type":"string"}}}`)}, run: runRecipeImport},
	}
}
func runRecipeCreate(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Title, Instruction string
		Trigger            recipe.Trigger
	}
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.recipes == nil {
		return nil, errNoRecipes
	}
	return a.recipes.Create(recipe.Recipe{Owner: tc.handle, Title: strings.TrimSpace(p.Title), Instruction: strings.TrimSpace(p.Instruction), Trigger: p.Trigger})
}
func runRecipeToggle(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		ID      string
		Enabled bool
	}
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.recipes == nil {
		return nil, errNoRecipes
	}
	return a.recipes.Update(tc.handle, p.ID, func(r *recipe.Recipe) error { r.Enabled = p.Enabled; return nil })
}
func runRecipeUpdate(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		ID, Title, Instruction string
		Trigger                *recipe.Trigger
	}
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.recipes == nil {
		return nil, errNoRecipes
	}
	return a.recipes.Update(tc.handle, p.ID, func(r *recipe.Recipe) error {
		if strings.TrimSpace(p.Title) != "" {
			r.Title = strings.TrimSpace(p.Title)
		}
		if strings.TrimSpace(p.Instruction) != "" {
			r.Instruction = strings.TrimSpace(p.Instruction)
		}
		if p.Trigger != nil {
			r.Trigger = *p.Trigger
		}
		return nil
	})
}
func runRecipeShare(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ ID string }
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.recipes == nil {
		return nil, errNoRecipes
	}
	r, e := a.recipes.Share(tc.handle, p.ID)
	if e != nil {
		return nil, e
	}
	return map[string]string{"code": r.ShareCode}, nil
}
func runRecipeImport(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ Code string }
	if e := json.Unmarshal(in, &p); e != nil {
		return nil, e
	}
	if a.recipes == nil {
		return nil, errNoRecipes
	}
	src, e := a.recipes.ByCode(p.Code)
	if e != nil {
		return nil, e
	}
	if !explicitYes(tc.userText) {
		return map[string]any{
			"confirmation_required": true,
			"recipe":                src,
			"note":                  "[internal note — do not quote, reply in the user's language] show the person the full recipe and ask if they want to connect it; import only after explicit 'yes'",
		}, nil
	}
	return a.recipes.Import(tc.handle, p.Code)
}

// Wake runs a recipe without treating it as a user message. A blank answer is deliberate silence.
func (a *Agent) Wake(ctx context.Context, r recipe.Recipe) (string, error) {
	if a.recipes == nil {
		return "", errNoRecipes
	}
	ctx = claude.WithTurn(ctx)
	now := a.now().In(a.loc)
	u := a.store.User(r.Owner, a.defaultCity)
	known, ok := kino.CityByID(u.City)
	if !ok {
		known, _ = kino.CityByID(a.defaultCity)
	}
	def, _ := kino.CityByID(a.defaultCity)
	tc := toolCtx{handle: r.Owner, city: known.ID, now: now, automation: true}
	note := fmt.Sprintf("[internal note — do not quote, reply in the user's language] [Automation '%s': %s. If there's nothing to tell the person, answer with an empty string. You can't send emails, write or call establishments, make purchases or reservations without new explicit confirmation: only suggest this to the person.]", r.Title, r.Instruction)
	system := a.buildSystemBlocks(r.Owner, u, now, known.Name, def.Name, a.outreach.Active(r.Owner), a.computerLine(r.Owner)+a.tasksLine(r.Owner))
	reply, e := a.runConversation(ctx, tc, system, append(historyMessages(u.History), claude.UserText(note)))
	if e != nil {
		return "", e
	}
	return strings.TrimSpace(reply), nil
}
