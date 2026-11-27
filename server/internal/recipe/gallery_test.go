package recipe

import (
	"strings"
	"testing"
	"time"
)

func TestSafetyIssuesRejectsPersonalDataAndActions(t *testing.T) {
	for _, text := range []string{
		"Напомни написать на a@example.com",
		"Проверь +7 (701) 123-45-67",
		"Напомни про встречу на ул. Абая 10",
		"Меня зовут Алия, напомни про неё",
		"Купи билеты в пятницу",
	} {
		if issues := SafetyIssues(text); len(issues) == 0 {
			t.Fatalf("SafetyIssues(%q) accepted unsafe recipe", text)
		}
	}
	if issues := SafetyIssues("В пятницу предложи фильмы на вечер"); len(issues) != 0 {
		t.Fatalf("safe recipe issues = %v", issues)
	}
}

func TestGalleryModerationAndImportCountsInstalls(t *testing.T) {
	s, err := Open(t.TempDir(), 10, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := s.Create(Recipe{Owner: "tg:author", Title: "Кино в пятницу", Instruction: "Предложи фильмы на вечер", Trigger: Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{time.Friday}, Hour: 18}})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.Submit("tg:author", source.ID, "Кино", "Аня")
	if err != nil || pending.Status != StatusPending || pending.Public {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if got := s.Catalog("", "", "popular"); len(got) != 0 {
		t.Fatalf("pending recipe leaked into catalog: %+v", got)
	}
	approved, err := s.Moderate(source.ID, true)
	if err != nil || !approved.Public || approved.Status != StatusApproved {
		t.Fatalf("approved = %+v, %v", approved, err)
	}
	visible, err := s.PublicByCode(approved.ShareCode)
	if err != nil || visible.Owner != "" || visible.Title != approved.Title {
		t.Fatalf("public recipe = %+v, %v", visible, err)
	}
	copy, err := s.Import("tg:friend", approved.ShareCode)
	if err != nil || !copy.Enabled || copy.Owner != "tg:friend" || copy.Public {
		t.Fatalf("import = %+v, %v", copy, err)
	}
	stored, _ := s.Get(source.ID)
	if stored.Installs != 1 {
		t.Fatalf("installs = %d, want 1", stored.Installs)
	}
	if _, err := s.Unpublish("tg:author", source.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Catalog("", "", "popular"); len(got) != 0 {
		t.Fatalf("unpublished recipe remained in catalog: %+v", got)
	}
}

func TestEnsureStartersAddsEachRecipeOnce(t *testing.T) {
	s, _ := Open(t.TempDir(), 50, []byte("01234567890123456789012345678901"))
	if err := s.EnsureStarters(); err != nil {
		t.Fatal(err)
	}
	if got := len(s.List("ziz")); got != 12 {
		t.Fatalf("starter recipes = %d, want 12", got)
	}
	if err := s.EnsureStarters(); err != nil {
		t.Fatal(err)
	}
	if got := len(s.List("ziz")); got != 12 {
		t.Fatalf("starters duplicated: %d", got)
	}
	if recipes := s.Catalog("кино", "Кино", "popular"); len(recipes) == 0 || !strings.Contains(strings.ToLower(recipes[0].Title), "кино") {
		t.Fatalf("catalog search = %+v", recipes)
	}
}
