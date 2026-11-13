package templates

// UI holds the static page chrome (section headers, RSVP button text, …)
// in whatever language(s) SiteContent.Lang asks for. Free text the person
// dictated (title, story, program items, …) is never translated here.
type UI struct {
	When       string
	Venue      string
	Address    string
	DressCode  string
	MapLink    string
	Program    string
	Gallery    string
	Contact    string
	RSVPHeader string
	RSVPYes    string
	RSVPMaybe  string
	RSVPNo     string
	RSVPName   string
	RSVPGuests string
	RSVPWish   string
	RSVPSubmit string
	Where      string
	GoogleMaps string
	TwoGIS     string
	MadeWith   string
	Call       string
	RSVPNote   string
	Countdown  string
	Days       string
	Hours      string
	Minutes    string
	Seconds    string
	Colors     string
	Open       string
	Waiting    string
	DearGuests string
	WithLove   string
}

// pick resolves one label for lang: kk alone for LangKK, "ru / kk" for
// LangBoth, ru for everything else (including the empty default).
func pick(ru, kk string, lang Lang) string {
	switch lang {
	case LangKK:
		return kk
	case LangBoth:
		return ru + " / " + kk
	default:
		return ru
	}
}

func newUI(lang Lang) UI {
	return UI{
		When:       pick("Когда", "Қашан", lang),
		Venue:      pick("Место", "Орын", lang),
		Address:    pick("Адрес", "Мекенжай", lang),
		DressCode:  pick("Дресс-код", "Киім үлгісі", lang),
		MapLink:    pick("Посмотреть на карте", "Картадан қарау", lang),
		Program:    pick("Программа вечера", "Кеш бағдарламасы", lang),
		Gallery:    pick("Фото", "Фотолар", lang),
		Contact:    pick("Контакты", "Байланыс", lang),
		RSVPHeader: pick("Вы придёте?", "Келесіз бе?", lang),
		RSVPYes:    pick("Приду", "Келемін", lang),
		RSVPMaybe:  pick("Пока не знаю", "Білмеймін", lang),
		RSVPNo:     pick("Не смогу", "Келе алмаймын", lang),
		RSVPName:   pick("Ваше имя", "Атыңыз", lang),
		RSVPGuests: pick("Сколько гостей (с вами)", "Қанша қонақ", lang),
		RSVPWish:   pick("Пожелание (необязательно)", "Тілек (міндетті емес)", lang),
		RSVPSubmit: pick("Отправить ответ", "Жауап жіберу", lang),
		Where:      pick("Где", "Қайда", lang),
		GoogleMaps: "Google Maps",
		TwoGIS:     pick("2ГИС", "2GIS", lang),
		MadeWith:   pick("Сайт сделан в Ziz", "Сайтты Ziz жасады", lang),
		Call:       pick("Позвонить", "Қоңырау шалу", lang),
		Countdown:  pick("До праздника осталось", "Тойға дейін қалды", lang),
		Days:       pick("дней", "күн", lang),
		Hours:      pick("часов", "сағат", lang),
		Minutes:    pick("минут", "минут", lang),
		Seconds:    pick("секунд", "секунд", lang),
		Colors:     pick("Палитра для гостей", "Қонақтарға арналған түстер", lang),
		Open:       pick("Нажмите, чтобы открыть", "Ашу үшін басыңыз", lang),
		Waiting:    pick("Ждём вас!", "Сіздерді күтеміз!", lang),
		DearGuests: pick("Дорогие родные и друзья!", "Құрметті ағайын, дос-жаран!", lang),
		WithLove:   pick("С любовью,", "Ізгі тілекпен,", lang),
		RSVPNote:   pick("Ответьте, пожалуйста, — так мы всё подготовим заранее", "Жауап беріңізші — бәрін алдын ала дайындаймыз", lang),
	}
}
