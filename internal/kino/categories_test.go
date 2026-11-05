package kino

import "testing"

func TestFindCategory(t *testing.T) {
	for in, want := range map[string]int{
		"концерт": 3, "концерты": 3, "Концерт": 3,
		"театр": 4, "театры": 4, "спектакль": 4,
		"стендап": 11, "standup": 11, "стенд-ап": 11, "комедия": 11,
		"спорт": 5, "матч": 5,
		"тур": 8, "туры": 8,
		"дети": 9, "family": 9,
		"искусство": 1, "выставка": 1,
		"фильм": 0, "": 0,
	} {
		c, ok := FindCategory(in)
		if want == 0 && ok || want != 0 && (!ok || c.ID != want) {
			t.Errorf("FindCategory(%q) = %v %v, want %d", in, c, ok, want)
		}
	}
}

func TestCategoryByID(t *testing.T) {
	for _, c := range Categories {
		got, ok := CategoryByID(c.ID)
		if !ok || got != c {
			t.Errorf("CategoryByID(%d) = %v %v, want %v", c.ID, got, ok, c)
		}
	}
	if _, ok := CategoryByID(999); ok {
		t.Fatal("unknown id must not resolve")
	}
}
