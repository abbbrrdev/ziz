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
	if err := RenderProgressPage(&b, h, time.Now()); err != nil {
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
	if err := RenderProgressPage(&b, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "на паузе") {
		t.Fatal("expected the paused badge")
	}
}

func TestRenderProgressPageOGTags(t *testing.T) {
	h := Helper{Name: "Зал", Icon: "🏋️", Goal: "ходить в зал"}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, `property="og:title"`) || !strings.Contains(out, `property="og:description"`) {
		t.Fatal("expected Open Graph meta tags")
	}
}

func TestRenderProgressPageNoEntriesMessage(t *testing.T) {
	h := Helper{Name: "Зал", Icon: "🏋️", Goal: "ходить в зал"}
	var b strings.Builder
	if err := RenderProgressPage(&b, h, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "Пока нет записей") {
		t.Fatal("expected the empty-journal message")
	}
}

func TestLast14DaysChartHasNoFutureBug(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	h := Helper{Entries: []Entry{{At: now, Text: "x"}, {At: now.AddDate(0, 0, -13), Text: "y"}}}
	bars := last14Days(h, now)
	if len(bars) != 14 {
		t.Fatalf("len = %d, want 14", len(bars))
	}
	if bars[13].Count != 1 || bars[0].Count != 1 {
		t.Fatalf("today and 13 days ago should each have one entry: %+v", bars)
	}
}
