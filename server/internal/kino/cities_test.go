package kino

import "testing"

func TestFindCity(t *testing.T) {
	for in, want := range map[string]int{
		"Алматы": 2, "almaty": 2, "алма-ата": 2, "Нур-Султан": 1, "астана": 1,
		"Шымкенте": 18, "в Караганде": 0, "Караганде": 7, "Oskemen": 17, "Кызылорда": 9,
		"г. Тараз": 14, "Актобе": 4, "Москва": 0, "": 0,
	} {
		c, ok := FindCity(in)
		if want == 0 && ok || want != 0 && (!ok || c.ID != want) {
			t.Errorf("FindCity(%q) = %v %v, want %d", in, c, ok, want)
		}
	}
}

func TestNearestCity(t *testing.T) {
	// Khan Shatyr, Astana
	if c, km, ok := NearestCity(51.1324, 71.4036, 50); !ok || c.ID != 1 || km > 5 {
		t.Fatalf("Khan Shatyr → %v %.1f %v", c, km, ok)
	}
	// Dostyk Plaza, Almaty
	if c, _, ok := NearestCity(43.2330, 76.9566, 50); !ok || c.ID != 2 {
		t.Fatalf("Dostyk Plaza → %v %v", c, ok)
	}
	// Moscow — no kino.kz city nearby
	if _, _, ok := NearestCity(55.7558, 37.6173, 80); ok {
		t.Fatal("Moscow must not resolve")
	}
	for _, c := range Cities {
		if _, ok := CityByID(c.ID); !ok {
			t.Fatalf("dup/broken id %d", c.ID)
		}
	}
}
