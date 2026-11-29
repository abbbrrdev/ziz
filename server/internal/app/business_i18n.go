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
	if strings.ContainsAny(msg.Text, "әғқңөұүһіӘҒҚҢӨҰҮҺІ") {
		return "kk"
	}
	if msg.LanguageCode == "kk" || msg.LanguageCode == "ru" || msg.LanguageCode == "en" {
		return msg.LanguageCode
	}
	if strings.TrimSpace(msg.Text) != "" {
		for _, r := range msg.Text {
			if r >= 'А' && r <= 'я' || r == 'ё' || r == 'Ё' {
				return "ru"
			}
		}
		return "en"
	}
	return "ru"
}
