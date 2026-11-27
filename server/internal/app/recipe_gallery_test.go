package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/web"
)

func newRecipeGalleryTestApp(t *testing.T) (*app, *recipe.Store) {
	t.Helper()
	a, _ := newCalendarTestApp(t)
	rs, err := recipe.Open(t.TempDir(), 20, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.recipes = rs
	a.agent.SetRecipes(rs)
	a.web = web.New("https://ziz.example.kz", a.log)
	return a, rs
}

func approveGalleryRecipe(t *testing.T, rs *recipe.Store, title, instruction string) recipe.Recipe {
	t.Helper()
	r, err := rs.Create(recipe.Recipe{Owner: "tg:author", Title: title, Instruction: instruction, Trigger: recipe.Trigger{Kind: "schedule", Every: "daily", Hour: 9}})
	if err != nil {
		t.Fatal(err)
	}
	r, err = rs.Submit("tg:author", r.ID, "Работа", "Аня")
	if err != nil {
		t.Fatal(err)
	}
	r, err = rs.Moderate(r.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRecipeCatalogRendersEscapedCardsAndDeepLink(t *testing.T) {
	a, rs := newRecipeGalleryTestApp(t)
	a.telegramBot = "ziz_test_bot"
	item := approveGalleryRecipe(t, rs, `<script>alert("x")</script>`, `Проверь <img src=x onerror=alert(1)>`)
	w := httptest.NewRecorder()
	a.handleRecipeCatalog(w, httptest.NewRequest(http.MethodGet, "/recipes?category=%D0%A0%D0%B0%D0%B1%D0%BE%D1%82%D0%B0", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") {
		t.Fatalf("catalog rendered unescaped HTML: status=%d body=%s", w.Code, body)
	}
	if !strings.Contains(body, "&lt;script&gt;") || !strings.Contains(body, "start=recipe_"+item.ShareCode) {
		t.Fatalf("catalog omitted escaped recipe or Telegram deep link: %s", body)
	}
	if !strings.Contains(body, `property="og:title"`) || !strings.Contains(body, "Подключить в WhatsApp") {
		t.Fatalf("catalog lacks Open Graph or channel buttons: %s", body)
	}
}
