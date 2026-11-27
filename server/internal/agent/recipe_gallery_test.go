package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/recipe"
)

func TestPublishRecipeRequiresConfirmationAndQueuesModeration(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	rs, err := recipe.Open(t.TempDir(), 10, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetRecipes(rs)
	a.SetRecipeGallery(true)
	created, err := rs.Create(recipe.Recipe{Owner: "tg:1", Title: "Кино в пятницу", Instruction: "Предложи фильмы на вечер", Trigger: recipe.Trigger{Kind: "schedule", Every: "daily", Hour: 18}})
	if err != nil {
		t.Fatal(err)
	}
	reviewed, notified := false, recipe.Recipe{}
	a.SetRecipeReviewer(func(_ context.Context, text string) (bool, error) {
		reviewed = text != ""
		return true, nil
	})
	a.SetRecipePublishedNotifier(func(_ context.Context, r recipe.Recipe) { notified = r })
	payload, _ := json.Marshal(map[string]string{"id": created.ID, "category": "Кино"})
	result, err := runRecipePublish(context.Background(), a, toolCtx{handle: "tg:1", userText: "опубликуй"}, payload)
	if err != nil || !result.(map[string]any)["confirmation_required"].(bool) || reviewed || notified.ID != "" {
		t.Fatalf("initial publish = %#v, err=%v reviewed=%v notified=%+v", result, err, reviewed, notified)
	}
	result, err = runRecipePublish(context.Background(), a, toolCtx{handle: "tg:1", userText: "да"}, payload)
	if err != nil || !reviewed || notified.ID != created.ID || result.(map[string]any)["status"] != recipe.StatusPending {
		t.Fatalf("confirmed publish = %#v, err=%v reviewed=%v notified=%+v", result, err, reviewed, notified)
	}
}

func TestRecipeGalleryToolsStayHiddenUntilEnabled(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	if _, ok := a.toolIndex["catalog_recipes"]; ok {
		t.Fatal("catalog tool exposed while gallery is disabled")
	}
	a.SetRecipeGallery(true)
	if _, ok := a.toolIndex["catalog_recipes"]; !ok {
		t.Fatal("catalog tool missing after enabling gallery")
	}
}

func TestImportRecipeRequiresConfirmationAndCountsCatalogInstall(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	rs, _ := recipe.Open(t.TempDir(), 10, []byte("01234567890123456789012345678901"))
	a.SetRecipes(rs)
	source, _ := rs.Create(recipe.Recipe{Owner: "tg:author", Title: "Курс", Instruction: "Покажи курс доллара", Trigger: recipe.Trigger{Kind: "schedule", Every: "daily", Hour: 9}})
	source, _ = rs.Submit("tg:author", source.ID, "Деньги", "аноним")
	source, _ = rs.Moderate(source.ID, true)
	payload, _ := json.Marshal(map[string]string{"code": source.ShareCode})
	result, err := runRecipeImport(context.Background(), a, toolCtx{handle: "tg:friend", userText: "рецепт " + source.ShareCode}, payload)
	if err != nil || !result.(map[string]any)["confirmation_required"].(bool) {
		t.Fatalf("unconfirmed import = %#v, %v", result, err)
	}
	result, err = runRecipeImport(context.Background(), a, toolCtx{handle: "tg:friend", userText: "да"}, payload)
	imported := result.(recipe.Recipe)
	if err != nil || !imported.Enabled || imported.Owner != "tg:friend" {
		t.Fatalf("imported = %+v, err=%v", imported, err)
	}
	stored, _ := rs.Get(source.ID)
	if stored.Installs != 1 {
		t.Fatalf("installs = %d", stored.Installs)
	}
}

func TestPublishRecipeRejectsPersonalDataBeforeModelReview(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	rs, _ := recipe.Open(t.TempDir(), 10, []byte("01234567890123456789012345678901"))
	a.SetRecipes(rs)
	a.SetRecipeGallery(true)
	created, _ := rs.Create(recipe.Recipe{Owner: "tg:1", Title: "Позвони мне", Instruction: "Напомни проверить +7 701 123 45 67", Trigger: recipe.Trigger{Kind: "schedule", Every: "daily", Hour: 9}})
	a.SetRecipeReviewer(func(context.Context, string) (bool, error) {
		t.Fatal("model review must not see obvious personal data")
		return true, nil
	})
	payload, _ := json.Marshal(map[string]string{"id": created.ID, "category": "Работа"})
	if _, err := runRecipePublish(context.Background(), a, toolCtx{handle: "tg:1", userText: "да"}, payload); err == nil {
		t.Fatal("personal data recipe was queued")
	}
}
