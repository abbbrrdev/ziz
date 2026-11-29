package businessmode

import "testing"

func TestPriceReplyAllowed(t *testing.T) {
	p := Profile{Address: "Абая 15", Services: []Service{{Name: "Стрижка", Price: "6 000 ₸", DurationMinutes: 60}}, Rules: "Для студентов скидка 10%"}
	tests := []struct {
		reply string
		ok    bool
	}{
		{"Стрижка стоит 6000 ₸ и длится 60 минут.", true},
		{"Стрижка: 6 000 тенге.", true},
		{"Стрижка 6 000 ₸.", true},
		{"Скидка 50%", false},
		{"Скидка 50 процентов", false},
		{"Студенческая скидка 10%", false},
		{"За 3000 сделаю", false},
		{"Услуга стоит 3000 ₸", false},
		{"Цена 6000 долларов", false},
		{"За три тысячи сделаю", false},
		{"скидка пятьдесят процентов", false},
		{"for three thousand tenge", false},
		{"бес мың теңге", false},
		{"50 пайыз жеңілдік", false},
		{"Жду вас 2026-11-29 в 18:30", true},
		{"Жду вас 29 ноября в 18:30", true},
		{"Наш адрес: Абая 15", true},
		{"Услуга длится 90 минут", false},
		{"Цена 10.5", false},
		{"Сделаю бесплатно", false},
		{"This is free", false},
		{"Бұл тегін", false},
		{"За 3 0 0 0 сделаю", false},
		{"За 3\u200b000 сделаю", false},
		{"За ٣٠٠٠ сделаю", false},
		{"Скидка 10:00%", false},
		{"бес жүзге жасаймын", false},
		{"жарты бағасына", false},
		{"сделаю за полторы", false},
		{"скидка 6000 ₸", false},
		{"за 6000 сделаю другую услугу", false},
		{"Стрижка 6000 ₸", true},
	}
	for _, tc := range tests {
		if got := PriceReplyAllowed(p, tc.reply); got != tc.ok {
			t.Errorf("PriceReplyAllowed(%q)=%v want %v", tc.reply, got, tc.ok)
		}
	}
}

func TestFreeServiceRequiresExactServiceAndZeroPrice(t *testing.T) {
	p := Profile{Services: []Service{{Name: "Консультация", Price: "0 ₸"}, {Name: "Стрижка", Price: "6000 ₸"}}}
	for _, tt := range []struct {
		s    string
		want bool
	}{{"Консультация бесплатно", true}, {"Стрижка бесплатно", false}, {"Бесплатно", false}, {"Консультация и Стрижка бесплатно", false}, {"Консультация бесценно бесплатно", true}} {
		if got := PriceReplyAllowed(p, tt.s); got != tt.want {
			t.Errorf("%q: got %v want %v", tt.s, got, tt.want)
		}
	}
}
