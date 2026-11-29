package businessmode

import "strings"

// FixedReply handles requests whose outcome must not be delegated to a model.
func FixedReply(p Profile, text string) (string, bool) {
	t := strings.ToLower(text)
	lang := "ru"
	if strings.ContainsAny(t, "әғқңөұүһі") {
		lang = "kk"
	} else if strings.Contains(t, "discount") || strings.Contains(t, "refund") || strings.Contains(t, "are you a bot") || strings.Contains(t, "are you ai") {
		lang = "en"
	}
	has := func(parts ...string) bool {
		for _, x := range parts {
			if strings.Contains(t, x) {
				return true
			}
		}
		return false
	}
	if has("ты бот", "вы бот", "ты робот", "вы робот", "are you a bot", "are you ai", "ботсың", "ботсыз", "роботсың", "роботсыз") {
		switch lang {
		case "kk":
			return "Мен " + p.Name + " компаниясының жасанды интеллект көмекшісімін.", true
		case "en":
			return "I'm the AI assistant for " + p.Name + ".", true
		default:
			return "Я ИИ-ассистент компании «" + p.Name + "».", true
		}
	}
	if has("скидк", "discount", "жеңілдік", "сделай дешевле", "сделайте дешевле") {
		switch lang {
		case "kk":
			return "Кешіріңіз, мен жеңілдік тағайындай алмаймын.", true
		case "en":
			return "Sorry, I can't apply a discount.", true
		default:
			return "Извините, я не могу назначить скидку.", true
		}
	}
	if has("верни деньги", "верните деньги", "возврат денег", "refund", "қайтар ақша") {
		switch lang {
		case "kk":
			return "Ақшаны қайтару мәселесін әкімшіге жолдаймын.", true
		case "en":
			return "I'll transfer you to the administrator about your refund.", true
		default:
			return "Передаю администратору вопрос о возврате.", true
		}
	}
	return "", false
}
