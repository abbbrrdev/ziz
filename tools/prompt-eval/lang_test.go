package main

import "testing"

func TestDetectLangDominantScript(t *testing.T) {
	for in, want := range map[string]string{
		"お茶 — чай, 500 иен\nラーメン — рамен, 900 иен":               "ru",
		"你好，我帮你订好了":                                              "zh",
		"Сәлем, бүгін ауа райы жақсы":                            "kk",
		"Пока ждём ответа от «Тәп-Тәтті» — написали им в 16:10.": "ru",
		"«Тәп-Тәтті» тапсырысты қабылдады":                       "kk",
		"Done, the table at Café Пушкин is booked for 8 pm":      "en",
		"Привет! Забронировал столик":                            "ru",
	} {
		if got := detectLang(in); got != want {
			t.Errorf("detectLang(%q) = %s, want %s", in, got, want)
		}
	}
}
