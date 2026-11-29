package app

import (
	"fmt"
	"github.com/rauan/ziz/internal/telegram"
	"strings"
)

func (m *businessManager) companyOwnerLang(owner int64) string {
	return m.a.userLang(fmt.Sprintf("tg:%d", owner))
}

// Prefer the language of the customer message over their device locale.
func companyClientLang(msg telegram.Message) string {
	text := strings.ToLower(strings.TrimSpace(msg.Text))
	if strings.ContainsAny(text, "әғқңөұүһі") {
		return "kk"
	}
	for _, word := range []string{"жазыл", "саламатсыз", "шебер", "бос уақыт", "рақмет", "бағасы"} {
		if strings.Contains(text, word) {
			return "kk"
		}
	}
	for _, r := range text {
		if (r >= 'а' && r <= 'я') || r == 'ё' {
			return "ru"
		}
	}
	for _, r := range text {
		if r >= 'a' && r <= 'z' {
			return "en"
		}
	}
	if msg.LanguageCode == "kk" || msg.LanguageCode == "ru" || msg.LanguageCode == "en" {
		return msg.LanguageCode
	}
	return "ru"
}
