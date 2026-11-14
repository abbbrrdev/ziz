package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/helpers"
)

func newHelperTestApp(t *testing.T) (*app, *dispatcher, *fakeSender, *helpers.Store) {
	t.Helper()
	a, _, _, d, sender := newTaskTestApp(t, &taskScriptedLLM{})
	a.cfg.PublicURL = "https://ziz.example.kz"
	a.cfg.HelpersPerUser = 5
	a.cfg.HelpersMaxDay = 6
	s, err := helpers.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.helpers = s
	return a, d, sender, s
}

func TestHelperManagerCreateFromTemplate(t *testing.T) {
	a, _, _, _ := newHelperTestApp(t)
	m := newHelperManager(a)
	h, url, err := m.CreateFromTemplate(context.Background(), "tg:1", helpers.Gym)
	if err != nil {
		t.Fatal(err)
	}
	if h.Kind != helpers.Gym || h.Owner != "tg:1" {
		t.Fatalf("created = %+v", h)
	}
	if url != "https://ziz.example.kz/h/"+h.Slug {
		t.Fatalf("url = %q", url)
	}
}

func TestHelperManagerCreateFromTemplateUnknownKind(t *testing.T) {
	a, _, _, _ := newHelperTestApp(t)
	m := newHelperManager(a)
	if _, _, err := m.CreateFromTemplate(context.Background(), "tg:1", "weird"); err == nil {
		t.Fatal("expected an error for an unknown template kind")
	}
}

func TestHelperManagerCreateCustomValidatesAndStores(t *testing.T) {
	a, _, _, s := newHelperTestApp(t)
	m := newHelperManager(a)
	h, _, err := m.CreateCustom(context.Background(), "tg:1", "Чтение", "📚", "читать 20 минут", "Прочитал сегодня?", []string{"21:00"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.Kind != helpers.Custom {
		t.Fatalf("kind = %v", h.Kind)
	}
	if got := s.List("tg:1"); len(got) != 1 {
		t.Fatalf("list = %+v", got)
	}
	if _, _, err := m.CreateCustom(context.Background(), "tg:1", "", "📚", "goal", "instr", []string{"21:00"}, nil); err == nil {
		t.Fatal("expected a validation error for an empty name")
	}
}

func TestHelperManagerListPauseDeleteLog(t *testing.T) {
	a, _, _, _ := newHelperTestApp(t)
	m := newHelperManager(a)
	h, _, err := m.CreateFromTemplate(context.Background(), "tg:1", helpers.Meal)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaused("tg:1", h.ID, true); err != nil {
		t.Fatal(err)
	}
	list := m.List("tg:1")
	if len(list) != 1 || !list[0].Paused {
		t.Fatalf("list = %+v", list)
	}
	if _, err := m.Log("tg:1", h.ID, "съел борщ", false); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete("tg:1", h.ID); err != nil {
		t.Fatal(err)
	}
	if len(m.List("tg:1")) != 0 {
		t.Fatal("deleted helper should no longer be listed")
	}
}

func TestTickHelperCheckinsSendsDueCheckin(t *testing.T) {
	a, d, sender, s := newHelperTestApp(t)
	if _, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Meal, Name: "Трекер питания", Icon: "🍽️",
		Goal: "есть осознанно", Instructions: "Как дела с едой?", CheckinTimes: []string{"13:00"}}, 5); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 5, 13, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return day }
	a.tickHelperCheckins(context.Background(), d)
	got := waitForSent(t, sender, 1)
	if !strings.Contains(got[0], "Как дела с едой?") {
		t.Fatalf("check-in text = %v", got)
	}
}

func TestTickHelperCheckinsRespectsQuietHours(t *testing.T) {
	a, d, sender, s := newHelperTestApp(t)
	if _, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Focus, Name: "Фокус", Icon: "🎯",
		Goal: "фокус", Instructions: "Начинаем спринт?", CheckinTimes: []string{"23:00"}}, 5); err != nil {
		t.Fatal(err)
	}
	night := time.Date(2026, 1, 5, 23, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return night }
	a.tickHelperCheckins(context.Background(), d)
	time.Sleep(50 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("quiet hours must suppress the check-in: %v", got)
	}
}

func TestTickHelperCheckinsRespectsDailyLimit(t *testing.T) {
	a, d, sender, s := newHelperTestApp(t)
	a.cfg.HelpersMaxDay = 1
	if _, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Meal, Name: "Еда", Icon: "🍽️",
		Goal: "еда", Instructions: "Чек-ин 1", CheckinTimes: []string{"13:00"}}, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Focus, Name: "Фокус", Icon: "🎯",
		Goal: "фокус", Instructions: "Чек-ин 2", CheckinTimes: []string{"13:00"}}, 5); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 5, 13, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return day }
	a.tickHelperCheckins(context.Background(), d)
	got := waitForSent(t, sender, 1)
	time.Sleep(50 * time.Millisecond)
	if len(sender.snapshot()) != 1 {
		t.Fatalf("daily limit of 1 across both helpers must cap total sends: %v", got)
	}
}

func TestHelperMealPhotoCheckInLogsEntryAndReplies(t *testing.T) {
	a, _, _, s := newHelperTestApp(t)
	llm := &stubLLM{text: `{"note":"Тарелка с курицей и овощами — выглядит сбалансированно"}`}
	a.helperMeal = helpers.NewMealClassifier(llm)
	h, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Meal, Name: "Трекер питания", Icon: "🍽️", Goal: "есть осознанно"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	handled := a.helperMealPhotoCheckIn(context.Background(), router{}, "tg:1", photoFixture(t), "image/png", "обед")
	if !handled {
		t.Fatal("expected the meal photo to be handled")
	}
	got, ok := s.Get("tg:1", h.ID)
	if !ok || len(got.Entries) != 1 || got.Entries[0].Text == "" {
		t.Fatalf("entry not logged: %+v, ok=%v", got, ok)
	}
}

func TestHelperMealPhotoCheckInConcernDoesNotLog(t *testing.T) {
	a, _, _, s := newHelperTestApp(t)
	a.helperMeal = helpers.NewMealClassifier(&stubLLM{text: `{"note":"еда"}`})
	h, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Meal, Name: "Трекер питания", Icon: "🍽️", Goal: "есть осознанно"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	handled := a.helperMealPhotoCheckIn(context.Background(), router{}, "tg:1", photoFixture(t), "image/png", "я сутки не ела")
	if !handled {
		t.Fatal("expected the concerning message to still be handled (with a support reply, not a log)")
	}
	got, _ := s.Get("tg:1", h.ID)
	if len(got.Entries) != 0 {
		t.Fatalf("a concerning caption must not be logged as a normal entry: %+v", got.Entries)
	}
}

func TestHelperMealPhotoCheckInNoActiveMealHelperFallsThrough(t *testing.T) {
	a, _, _, s := newHelperTestApp(t)
	a.helperMeal = helpers.NewMealClassifier(&stubLLM{text: `{"note":"еда"}`})
	// Only a paused meal helper and a non-meal helper exist — neither qualifies.
	if _, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Gym, Name: "Зал", Icon: "🏋️", Goal: "зал"}, 5); err != nil {
		t.Fatal(err)
	}
	h, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Meal, Name: "Еда", Icon: "🍽️", Goal: "еда"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaused("tg:1", h.ID, true); err != nil {
		t.Fatal(err)
	}
	if a.helperMealPhotoCheckIn(context.Background(), router{}, "tg:1", photoFixture(t), "image/png", "") {
		t.Fatal("expected the photo to fall through to the generic classifier")
	}
}

func TestHandleHelperPageServesAndReturns404(t *testing.T) {
	a, _, _, s := newHelperTestApp(t)
	h, err := s.Create(helpers.Helper{Owner: "tg:1", Kind: helpers.Gym, Name: "Зал", Icon: "🏋️", Goal: "ходить в зал"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /h/{slug}", a.handleHelperPage)

	req := httptest.NewRequest(http.MethodGet, "/h/"+h.Slug, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Зал") {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("expected a CSP header")
	}

	req = httptest.NewRequest(http.MethodGet, "/h/does-not-exist", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown slug status = %d, want 404", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Этот помощник удалён") || strings.Contains(body, "404 page not found") {
		t.Fatalf("expected our own branded 404 page, got: %s", body)
	}
}
