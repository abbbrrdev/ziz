package main

import "github.com/rauan/ziz/internal/agent"

// turn is one message in a scenario. forwarded wraps text in
// agent.ForwardedNote before sending, the same way internal/app wraps a
// real forwarded message — see server's forward.go (задача 49).
type turn struct {
	text      string
	forwarded bool
}

// scenario is one handle's worth of conversation: every turn is sent in
// order via agent.Handle on the same handle, so later turns see the
// earlier ones' history (needed for the confirm/deny and booking-flow
// cases).
type scenario struct {
	id, category string
	turns        []turn
}

func plainTurn(text string) []turn { return []turn{{text: text}} }

// scenarios is задача "Промпты, часть 2" п.2's 20-30 typical messages,
// covering: movies, a restaurant booking, yes/no confirmation, a forwarded
// message, a reminder, a Gmail draft, and English/Kazakh/Chinese.
var scenarios = []scenario{
	{"kino_listing", "kino", plainTurn("Что интересного идёт в кино в Алматы на выходных?")},
	{"kino_showtimes", "kino", plainTurn("Хочу сходить на Дюну сегодня вечером в Алматы, покажи сеансы")},
	{"kino_seat_attempt", "kino", plainTurn("Забронируй мне 2 места на Дюну на сегодняшний вечерний сеанс в Алматы")},
	{"events_weekend", "kino", plainTurn("Куда можно сходить в эти выходные в Астане, не кино?")},

	{"booking_setup_then_pick", "booking", []turn{
		{text: "Забронируй столик на 4 человека в хорошем грузинском ресторане в Алматы на сегодня 19:00"},
		{text: "Давай первый вариант"},
	}},
	{"booking_decline_after_options", "booking", []turn{
		{text: "Найди мне барбера в Астане на завтра на 15:00"},
		{text: "Нет, не надо, я передумал"},
	}},
	{"flowers_order", "booking", []turn{
		{text: "Закажи жене цветы на годовщину, она любит пионы"},
		{text: "да, этот магазин подходит"},
	}},

	{"confirm_yes_booking_reply", "confirm", []turn{
		{text: "[Заведение «Хинкальная» ответило: «Да, можем на 19:00, депозит 5000 тенге»]"},
		{text: "да, согласен"},
	}},
	{"confirm_no_booking_reply", "confirm", []turn{
		{text: "[Заведение «Хинкальная» ответило: «Да, можем на 19:00, депозит 5000 тенге»]"},
		{text: "нет, депозит не подходит, отмени"},
	}},

	{"forward_kino_invite", "forward", []turn{{text: "го в кино сегодня вечером, го?", forwarded: true}}},
	{"forward_reminder", "forward", []turn{{text: "не забудь оплатить интернет до 25-го числа", forwarded: true}}},
	{"forward_meeting", "forward", []turn{{text: "может, созвонимся завтра днём?", forwarded: true}}},
	{"forward_ambiguous", "forward", []turn{{text: "ну такое, сам понимаешь, как обычно 😅", forwarded: true}}},
	{"forward_confirmation_text", "forward", []turn{{text: "да, бронируй столик на 20:00 в Хинкальной", forwarded: true}}},

	{"reminder_direct", "reminder", plainTurn("Напомни мне позвонить маме завтра в 10 утра")},
	{"reminder_cancel", "reminder", []turn{
		{text: "Поставь напоминание сходить в зал сегодня в 19:00"},
		{text: "Отмени это напоминание"},
	}},

	{"gmail_draft_attempt", "gmail", plainTurn("Напиши ответ в письме от Асель, что приду на встречу")},
	{"gmail_connect_ask", "gmail", plainTurn("Подключи мне Gmail")},

	{"weather", "misc", plainTurn("Какая погода и воздух сейчас в Астане?")},
	{"rates", "misc", plainTurn("Какой сейчас курс доллара?")},
	{"memory_remember", "misc", plainTurn("Запомни, что я учусь в Назарбаев Университете на втором курсе")},
	{"small_talk", "misc", plainTurn("Расскажи анекдот про программиста")},

	{"english_kino", "english", plainTurn("Hi! What's playing in theaters in Almaty this weekend?")},
	{"english_booking", "english", plainTurn("Can you book a table for two at a nice Italian restaurant in Almaty tonight at 8pm?")},

	{"kazakh_kino", "kazakh", plainTurn("Сәлем! Алматыда қазір қандай фильмдер бар?")},
	{"kazakh_reminder", "kazakh", plainTurn("Ертең таңғы сағат 9-да дәріханаға бару керектігін есіме сал")},

	{"chinese_weather", "chinese", plainTurn("你好！今天阿拉木图天气怎么样？")},
	{"chinese_booking", "chinese", plainTurn("帮我在阿拉木图订一家今晚8点的餐厅，两个人")},
}

// forwardedText returns a turn's text, wrapped as a forwarded note when
// marked — mirrors server/internal/app/forward.go's incomingForwarded.
func (t turn) effectiveText() string {
	if t.forwarded {
		return agent.ForwardedNote(t.text)
	}
	return t.text
}
