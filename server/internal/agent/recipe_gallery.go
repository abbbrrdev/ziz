package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/recipe"
)

var errRecipeGalleryDisabled = errors.New("[internal note — do not quote, reply in the user's language] recipe catalog is off")

func galleryRecipeTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "catalog_recipes", Description: "Показать популярные или новые одобренные рецепты из публичного каталога. Если человек спрашивает популярные рецепты — вызови этот инструмент.", InputSchema: schema(`{"type":"object","properties":{"query":{"type":"string"},"category":{"type":"string","enum":["Кино","Деньги","Авто","Семья","Работа"]},"sort":{"type":"string","enum":["popular","new"]}}}`)}, run: runCatalogRecipes},
		{def: claude.Tool{Name: "preview_recipe", Description: "Показать полный одобренный рецепт из каталога по коду. Вызывай, когда человек пришёл по deep link «рецепт ZIZ-…»; затем покажи расписание и инструкцию, а подключай import_recipe только после отдельного явного «да».", InputSchema: schema(`{"type":"object","required":["code"],"properties":{"code":{"type":"string"}}}`)}, run: runPreviewRecipe},
		{def: claude.Tool{Name: "publish_recipe", Description: "Отправить мой рецепт на публикацию в каталог. Перед вызовом покажи человеку, что именно будет опубликовано, и попроси отдельное явное «да». Категория только Кино, Деньги, Авто, Семья или Работа; author_display пустой для «аноним».", InputSchema: schema(`{"type":"object","required":["id","category"],"properties":{"id":{"type":"string"},"category":{"type":"string","enum":["Кино","Деньги","Авто","Семья","Работа"]},"author_display":{"type":"string"}}}`)}, run: runRecipePublish},
		{def: claude.Tool{Name: "unpublish_recipe", Description: "Снять мой одобренный рецепт с публикации по прямой просьбе автора.", InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)}, run: runRecipeUnpublish},
	}
}

func runCatalogRecipes(_ context.Context, a *Agent, _ toolCtx, in json.RawMessage) (any, error) {
	if !a.recipeGallery || a.recipes == nil {
		return nil, errRecipeGalleryDisabled
	}
	var p struct{ Query, Category, Sort string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.Sort == "" {
		p.Sort = "popular"
	}
	return a.recipes.Catalog(p.Query, p.Category, p.Sort), nil
}

func runPreviewRecipe(_ context.Context, a *Agent, _ toolCtx, in json.RawMessage) (any, error) {
	if !a.recipeGallery || a.recipes == nil {
		return nil, errRecipeGalleryDisabled
	}
	var p struct{ Code string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	return a.recipes.PublicByCode(p.Code)
}

func runRecipePublish(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !a.recipeGallery || a.recipes == nil {
		return nil, errRecipeGalleryDisabled
	}
	var p struct {
		ID            string `json:"id"`
		Category      string `json:"category"`
		AuthorDisplay string `json:"author_display"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	src, err := a.recipes.Get(p.ID)
	if err != nil || src.Owner != tc.handle {
		return nil, errors.New("recipe not found")
	}
	publicationText := src.Title + "\n" + src.Instruction + "\n" + p.AuthorDisplay
	if issues := recipe.SafetyIssues(publicationText); len(issues) > 0 {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] recipe can't be published: found " + strings.Join(issues, ", "))
	}
	if !explicitYes(tc.userText) {
		return map[string]any{
			"confirmation_required": true,
			"recipe":                src,
			"note":                  "[internal note — do not quote, reply in the user's language] show the recipe and ask for separate explicit 'yes' to publish",
		}, nil
	}
	safe, err := a.reviewRecipe(ctx, publicationText)
	if err != nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] couldn't safely check the recipe; try again later")
	}
	if !safe {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] recipe can't be published: check found personal data or unsafe action")
	}
	published, err := a.recipes.Submit(tc.handle, p.ID, p.Category, p.AuthorDisplay)
	if err != nil {
		return nil, err
	}
	if a.recipePublished != nil {
		a.recipePublished(ctx, published)
	}
	return map[string]any{"status": published.Status, "recipe": published}, nil
}

func runRecipeUnpublish(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !a.recipeGallery || a.recipes == nil {
		return nil, errRecipeGalleryDisabled
	}
	var p struct{ ID string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	return a.recipes.Unpublish(tc.handle, p.ID)
}

var recipeSafetyPrompt = mustLoadPrompt("recipe_safety.md")

// reviewRecipe uses a small, isolated model call in addition to the local
// regular expressions. A model outage rejects publication rather than risking
// a public disclosure.
func (a *Agent) reviewRecipe(ctx context.Context, text string) (bool, error) {
	if a.recipeReviewer != nil {
		return a.recipeReviewer(ctx, text)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := a.llm.Create(ctx, claude.Request{
		MaxTokens: 40,
		System:    []claude.Block{{Type: "text", Text: recipeSafetyPrompt}},
		Messages:  []claude.Message{claude.UserText(text)},
	})
	if err != nil {
		return false, err
	}
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(resp.Text())), "SAFE"), nil
}
