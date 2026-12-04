package agent

import (
	"reflect"
	"testing"
)

func TestSplitBubblesDeduplicatesConsecutiveFailures(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"Привет\n---\nПривет", []string{"Привет"}},
		{"Не удалось найти варианты. Попробовать поискать по району?", []string{"Не удалось найти варианты."}},
		{"Не удалось найти варианты. В каком районе искать?", []string{"Не удалось найти варианты. В каком районе искать?"}},
		{"Не нашёл подходящих мест.\n---\nНе удалось найти. Попробовать поискать ещё?", []string{"Не нашёл подходящих мест."}},
		{"Не нашёл торт.\n---\nНашёл пирожные в кафе на Абая.", []string{"Не нашёл торт.", "Нашёл пирожные в кафе на Абая."}},
		{"Привет\n---\nКак дела?\n---\nПривет", []string{"Привет", "Как дела?", "Привет"}},
	} {
		if got := SplitBubbles(tc.input); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("SplitBubbles(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestGroupAllowsOnlyPublicSearchTool(t *testing.T) {
	if !groupToolAllowed("search__web_search") {
		t.Fatal("web search should be available in groups")
	}
	if groupToolAllowed("search__private_search") {
		t.Fatal("unknown search tools must remain private")
	}
}
