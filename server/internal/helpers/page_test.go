package helpers

import (
	"strings"
	"testing"
	"time"
)

func TestRenderProgressPageEscapesXSS(t *testing.T) {
	h := Helper{Name: `<script>alert(1)</script>`, Icon: "🍽️", Goal: `<img src=x onerror=alert(1)>`,
		Entries: []Entry{{At: time.Now(), Text: `<script>evil()</script>`}}}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now(), "", "ru"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Contains(out, "<script>") || strings.Contains(out, "<img src=x") {
		t.Fatalf("XSS payload was not escaped:\n%s", out)
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Fatal("expected the escaped form to appear")
	}
}

func TestRenderProgressPageShowsPausedBadge(t *testing.T) {
	h := Helper{Name: "Зал", Icon: "🏋️", Goal: "ходить в зал", Paused: true}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now(), "", "ru"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "на паузе") {
		t.Fatal("expected the paused badge")
	}
}

func TestRenderProgressPageOGTags(t *testing.T) {
	h := Helper{Name: "Зал", Icon: "🏋️", Goal: "ходить в зал", Kind: Gym}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now(), "https://ziz.example.kz/og/helper-gym.png", "ru"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, `property="og:title"`) || !strings.Contains(out, `property="og:description"`) {
		t.Fatal("expected Open Graph meta tags")
	}
	if !strings.Contains(out, `property="og:image" content="https://ziz.example.kz/og/helper-gym.png"`) {
		t.Fatalf("expected an og:image meta tag pointing at the helper's kind icon:\n%s", out)
	}
	if !strings.Contains(out, `property="og:image:width" content="1200"`) {
		t.Fatal("expected og:image:width")
	}
}

func TestRenderProgressPageOmitsImageMetaWithoutURL(t *testing.T) {
	h := Helper{Name: "Зал", Icon: "🏋️", Goal: "ходить в зал"}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now(), "", "ru"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "og:image") {
		t.Fatal("an empty imageURL must not produce an og:image tag")
	}
}

func TestOGImageNamePerKind(t *testing.T) {
	cases := map[Kind]string{Meal: "helper-meal.png", Gym: "helper-gym.png", Focus: "helper-focus.png", Custom: "helper-custom.png", Kind("weird"): "helper-custom.png"}
	for kind, want := range cases {
		if got := OGImageName(kind); got != want {
			t.Fatalf("OGImageName(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestRenderProgressPageEmptyStateHasKindHintNotBareMessage(t *testing.T) {
	h := Helper{Name: "Питание", Icon: "🍽️", Goal: "есть осознанно", Kind: Meal}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now(), "", "ru"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "Пока нет ни одной записи") {
		t.Fatal("expected the empty-journal headline")
	}
	if !strings.Contains(out, "фото тарелки") {
		t.Fatalf("expected the meal-specific hint, got:\n%s", out)
	}
}

func TestRenderProgressPageStreakDeclension(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		days      int
		num, word string
	}{{0, "0", "дней"}, {1, "1", "день"}, {2, "2", "дня"}, {4, "4", "дня"}, {5, "5", "дней"}, {11, "11", "дней"}, {21, "21", "день"}, {22, "22", "дня"}}
	for _, tc := range cases {
		var entries []Entry
		for i := 0; i < tc.days; i++ {
			entries = append(entries, Entry{At: now.AddDate(0, 0, -i), Text: "x"})
		}
		h := Helper{Name: "Зал", Icon: "🏋️", Entries: entries}
		var b strings.Builder
		if err := RenderProgressPage(&b, h, now, "", "ru"); err != nil {
			t.Fatal(err)
		}
		out := b.String()
		if !strings.Contains(out, `"streak-num">`+tc.num+`<`) {
			t.Fatalf("streak=%d: expected the number %q in the streak counter, got:\n%s", tc.days, tc.num, out)
		}
		if !strings.Contains(out, `"streak-label">`+tc.word) {
			t.Fatalf("streak=%d: expected the declined word %q next to it, got:\n%s", tc.days, tc.word, out)
		}
	}
}

func TestLast14DaysChartHasNoFutureBug(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	h := Helper{Entries: []Entry{{At: now, Text: "x"}, {At: now.AddDate(0, 0, -13), Text: "y"}}}
	bars := last14Days(h, now, "ru")
	if len(bars) != 14 {
		t.Fatalf("len = %d, want 14", len(bars))
	}
	if bars[13].Count != 1 || bars[0].Count != 1 {
		t.Fatalf("today and 13 days ago should each have one entry: %+v", bars)
	}
}

func TestRenderDeletedPageHasBrandedMessage(t *testing.T) {
	var b strings.Builder
	if err := RenderDeletedPage(&b, "ru"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "Этот помощник удалён") {
		t.Fatalf("expected the branded deleted message, got:\n%s", out)
	}
	if !strings.Contains(out, "Ziz") {
		t.Fatal("expected the Ziz brand footer")
	}
}
