package flights

import "testing"

func TestResolveCityHandlesRussianCasesAndAliases(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"Астана", "NQZ"},
		{"из Астаны", "NQZ"},
		{"Нур-Султан", "NQZ"},
		{"в Алматы", "ALA"},
		{"Алма-Аты", "ALA"},
		{"Шымкент", "CIT"},
		{"Стамбул", "IST"},
		{"в Дубае", "DXB"}, // not a listed form directly — falls through to "дубае"
		{"ALA", "ALA"},
		{"ist", "IST"},
	}
	for _, c := range cases {
		got, ok := ResolveCity(c.text)
		if !ok || got != c.want {
			t.Errorf("ResolveCity(%q) = %q,%v, want %q,true", c.text, got, ok, c.want)
		}
	}
}

func TestResolveCityUnknownFails(t *testing.T) {
	for _, text := range []string{"", "Урюпинск", "непонятный город", "абвг"} {
		if _, ok := ResolveCity(text); ok {
			t.Errorf("ResolveCity(%q) unexpectedly matched", text)
		}
	}
}
