package templates

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// xss is embedded in every free-text fixture field; it must never appear
// unescaped in rendered output.
const xss = `<script>alert(1)</script>&"'`

func fixture(k Kind) SiteContent {
	coords := Coordinates{Lat: 51.169, Lon: 71.449}
	base := SiteContent{
		Kind:      k,
		Lang:      LangBoth,
		Title:     "Айгерим " + xss,
		Occasion:  "Қыз ұзату " + xss,
		Date:      "14 марта 2026",
		Time:      "18:00",
		Venue:     "Ресторан Алтын " + xss,
		Address:   "пр. Мәңгілік Ел, 1 " + xss,
		Map:       &coords,
		DressCode: "Нарядно " + xss,
		Story:     "Как мы встретились.\n" + xss + "\n\nВторой абзац.",
		Program: []ProgramItem{
			{Time: "18:00", Title: "Сбор гостей " + xss},
			{Time: "19:00", Title: "Тосты"},
		},
		RSVP: true,
		Photos: []Photo{
			{URL: "https://example.com/a.jpg", Alt: "Фото 1 " + xss},
			{URL: "https://example.com/b.jpg", Alt: "Фото 2"},
		},
		Role:    "Фотограф " + xss,
		Phone:   "+7 701 000 0000",
		Socials: []string{"instagram.com/aigerim " + xss, "wa.me/77010000000"},
	}
	if k == Menu {
		base.MenuSections = []MenuSection{
			{Title: "Напитки " + xss, Items: []MenuItem{
				{Name: "Чай " + xss, Price: "500 ₸", Note: "с молоком"},
				{Name: "Кофе", Price: "900 ₸"},
			}},
			{Title: "Горячее", Items: []MenuItem{
				{Name: "Бешбармак", Price: "3500 ₸"},
			}},
		}
	}
	return base
}

func TestRenderAllKindsNoPanicAndEscaped(t *testing.T) {
	for _, k := range Kinds {
		for _, theme := range Themes(k) {
			for _, mode := range []Mode{ModeAuto, ModeLight, ModeDark} {
				for _, lang := range []Lang{LangRU, LangKK, LangBoth} {
					c := fixture(k)
					c.Theme = theme
					c.Mode = mode
					c.Lang = lang
					out, err := RenderString(c)
					if err != nil {
						t.Fatalf("%s/%s/%s/%s: %v", k, theme, mode, lang, err)
					}
					if strings.Contains(out, "<script>") {
						t.Fatalf("%s/%s/%s/%s: unescaped <script> in output", k, theme, mode, lang)
					}
					if !strings.Contains(out, "&lt;script&gt;") {
						t.Fatalf("%s/%s/%s/%s: expected escaped xss marker in output", k, theme, mode, lang)
					}
					if !strings.Contains(out, "<!DOCTYPE html>") {
						t.Fatalf("%s/%s/%s/%s: missing doctype", k, theme, mode, lang)
					}
				}
			}
		}
	}
}

func TestRenderUnknownKind(t *testing.T) {
	_, err := RenderString(SiteContent{Kind: "no-such-kind"})
	if err == nil {
		t.Fatal("expected error for unknown kind")
	}
}

func TestRenderUnknownThemeFallsBackToDefault(t *testing.T) {
	c := SiteContent{Kind: Wedding, Theme: "no-such-theme", Title: "Т"}
	out, err := RenderString(c)
	if err != nil {
		t.Fatal(err)
	}
	want := `data-theme="` + DefaultTheme(Wedding) + `"`
	if !strings.Contains(out, want) {
		t.Fatalf("expected fallback theme %q in output", want)
	}
}

func TestRenderMinimalContentHasNoPanicsAndSkipsOptionalSections(t *testing.T) {
	for _, k := range Kinds {
		out, err := RenderString(SiteContent{Kind: k, Title: "X"})
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		if strings.Contains(out, `class="rsvp"`) {
			t.Fatalf("%s: rsvp section rendered without RSVP=true", k)
		}
		if strings.Contains(out, `class="gallery"`) {
			t.Fatalf("%s: gallery rendered without photos", k)
		}
	}
}

func TestRenderModeAttribute(t *testing.T) {
	c := SiteContent{Kind: Wedding, Title: "Т", Mode: ModeDark}
	out, err := RenderString(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `data-mode="dark"`) {
		t.Fatal("expected data-mode=\"dark\" attribute")
	}
	c.Mode = ModeAuto
	out, err = RenderString(c)
	if err != nil {
		t.Fatal(err)
	}
	htmlTag := out[:strings.Index(out, "<head>")]
	if strings.Contains(htmlTag, "data-mode=") {
		t.Fatal("ModeAuto should not set data-mode on <html>")
	}
}

// TestGeneratePreview writes a rendered HTML page for every (kind, theme,
// mode) combination into preview/ so a browser can open them for a visual
// check. The directory is gitignored (see repo .gitignore) — this is a dev
// convenience, not part of the test's pass/fail signal.
func TestGeneratePreview(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Join(filepath.Dir(file), "preview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, k := range Kinds {
		for _, theme := range Themes(k) {
			for _, mode := range []Mode{ModeAuto, ModeLight, ModeDark} {
				c := fixture(k)
				c.Theme = theme
				c.Mode = mode
				out, err := RenderString(c)
				if err != nil {
					t.Fatalf("%s/%s/%s: %v", k, theme, mode, err)
				}
				modeName := string(mode)
				if modeName == "" {
					modeName = "auto"
				}
				path := filepath.Join(dir, string(k)+"-"+theme+"-"+modeName+".html")
				if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
