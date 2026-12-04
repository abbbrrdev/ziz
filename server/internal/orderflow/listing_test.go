package orderflow

import (
	"fmt"
	"strings"
	"testing"
)

func eightBranches() []Branch {
	districts := []string{"район Есиль", "район Сарыарка", "район Есиль", "район Алматы", "район Сарыарка", "район Есиль", "", "район Алматы"}
	var out []Branch
	for i, d := range districts {
		out = append(out, Branch{Name: "Тәп-Тәтті", District: d, Phone: fmt.Sprintf("+7705000000%d", i), Hours: "08:00–21:00",
			Lat: 51.10 + float64(i)*0.01, Lon: 71.40})
	}
	out[0].Address, out[0].Landmark = "пр. Мангилик Ел 55", "ТРЦ Хан Шатыр"
	return out
}

func TestListShowsFiveAndMoreGroupedByDistrict(t *testing.T) {
	bs := eightBranches()
	shown, more := Page(bs, "", 0)
	if len(shown) != 5 || more != 3 {
		t.Fatalf("shown %v more %d", shown, more)
	}
	// Есиль (0,2,5) first, then Сарыарка (1,4); Алматы and no-district later.
	if fmt.Sprint(shown) != "[0 2 5 1 4]" {
		t.Fatalf("order %v", shown)
	}
	text := List{Business: "Тәп-Тәтті", City: "Астана", Branches: bs, Shown: shown, More: more, Private: true}.Text()
	for _, s := range []string{
		"У Тәп-Тәтті в Астане 8 точек:",
		"1) пр. Мангилик Ел 55 · ТРЦ Хан Шатыр · 08:00–21:00 · +77050000000",
		"2) район Есиль · 08:00–21:00",
		"И ещё 3 — напишите «ещё» или район.",
		"Пришлите локацию — покажу ближайшую.",
		"С какой забираете?",
	} {
		if !strings.Contains(text, s) {
			t.Fatalf("missing %q in\n%s", s, text)
		}
	}
	if strings.Contains(text, "6)") || strings.Contains(text, "уже выше") {
		t.Fatalf("too much:\n%s", text)
	}
	if shown, more := Page(bs, "", 1); fmt.Sprint(shown) != "[3 7 6]" || more != 0 {
		t.Fatalf("page 2: %v %d", shown, more)
	}
}

func TestListSortsByLocationAndFiltersDistrict(t *testing.T) {
	bs := WithDistances(eightBranches(), 51.171, 71.40) // next to branch 7
	shown, more := Page(bs, "", 0)
	if shown[0] != 7 || shown[1] != 6 || more != 3 {
		t.Fatalf("nearest first: %v %d", shown, more)
	}
	text := List{Business: "Тәп-Тәтті", City: "Астана", Branches: bs, Shown: shown, More: more, Private: true}.Text()
	if !strings.Contains(text, "1) район Алматы · 08:00–21:00 · +77050000007 · 100 м от вас") || strings.Contains(text, "Пришлите локацию") {
		t.Fatalf("text:\n%s", text)
	}
	if d := MatchDistrict(bs, "лучше в центре"); d != "" {
		t.Fatalf("no district expected: %q", d)
	}
	d := MatchDistrict(bs, "давайте в Сарыарке")
	shown, more = Page(bs, d, 0)
	if d != "район Сарыарка" || fmt.Sprint(shown) != "[4 1]" || more != 0 {
		t.Fatalf("district %q %v %d", d, shown, more)
	}
}
