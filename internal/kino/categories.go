package kino

import "strings"

// Category is one kind of event kino.kz sells besides movies (concerts,
// theatre, standup, ...). IDs are kino.kz's own "event_type_id".
type Category struct {
	ID   int
	Slug string // used in kino.kz URLs, e.g. "concert"
	Name string // Russian
}

var Categories = []Category{
	{3, "concert", "Концерт"},
	{4, "theatre", "Театр"},
	{11, "standup", "Стендап"},
	{5, "sport", "Спорт"},
	{8, "tours", "Туры"},
	{9, "family", "Детям"},
	{1, "art", "Искусство"},
	{10, "entertainment", "Развлечения"},
	{6, "other", "Другое"},
}

// categoryAliases maps other words people actually type to a category.
var categoryAliases = map[string]int{
	"концерты": 3, "музыка": 3, "concert": 3,
	"театры": 4, "спектакль": 4, "спектакли": 4, "theatre": 4, "theater": 4,
	"стенд-ап": 11, "стендапе": 11, "stand-up": 11, "standup": 11, "комедия": 11, "камеди": 11,
	"спорта": 5, "матч": 5, "матчи": 5, "sport": 5,
	"тур": 8, "туры": 8, "путешествия": 8, "экскурсия": 8, "экскурсии": 8, "tour": 8, "tours": 8,
	"дети": 9, "детям": 9, "детские": 9, "семья": 9, "семейные": 9, "family": 9, "kids": 9,
	"выставка": 1, "выставки": 1, "искусства": 1, "art": 1,
	"развлечение": 10, "шоу": 10, "entertainment": 10,
	"другое": 6, "прочее": 6, "other": 6,
}

// CategoryByID returns the category with the given event_type_id.
func CategoryByID(id int) (Category, bool) {
	for _, c := range Categories {
		if c.ID == id {
			return c, true
		}
	}
	return Category{}, false
}

// FindCategory resolves a category typed by a human ("концерт", "стендап",
// "sport"). Matches the exact Russian name, the URL slug, or a common alias.
func FindCategory(name string) (Category, bool) {
	q := strings.ToLower(strings.TrimSpace(name))
	if q == "" {
		return Category{}, false
	}
	if id, ok := categoryAliases[q]; ok {
		return CategoryByID(id)
	}
	for _, c := range Categories {
		if strings.ToLower(c.Name) == q || c.Slug == q {
			return c, true
		}
	}
	return Category{}, false
}
