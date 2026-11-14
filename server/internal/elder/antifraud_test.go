package elder

import "testing"

// Real-world scammer scripts, Russian and Kazakh, as reported by victims and
// banks' own anti-fraud warnings — see docs/tasks/19-elder-mode.md, point 3.
func TestScamSignalRealPhrasings(t *testing.T) {
	cases := []struct {
		text string
		want ScamCategory
	}{
		{"Здравствуйте, это служба безопасности банка, с вашей картой проблема", ScamBankSecurity},
		{"Я сотрудник банка, звонок зафиксирован, слушайте внимательно", ScamBankSecurity},
		{"Сәлеметсіз бе, банктің қауіпсіздік қызметі хабарласып тұр", ScamBankSecurity},
		{"Сейчас придёт смс с кодом, назовите код, чтобы мы отменили операцию", ScamSMSCode},
		{"Продиктуйте код из сообщения, который только что пришёл", ScamSMSCode},
		{"Қазір сізге құпия код келеді, сол кодты айтыңыз", ScamSMSCode},
		{"Для отмены операции назовите три цифры с обратной стороны карты, CVV", ScamCardData},
		{"Скажите номер карты и срок действия карты назовите", ScamCardData},
		{"Картаңыздың нөмірін және құпия кодын айтыңызшы", ScamCardData},
		{"Чтобы спасти деньги, срочно переведите деньги на этот номер карты", ScamMoneyTransfer},
		{"Переведите на карту 4400 1234 5678 9012 прямо сейчас, иначе деньги сгорят", ScamMoneyTransfer},
		{"Апашым, картаға ақша аударыңызшы, өте жедел керек", ScamMoneyTransfer},
		{"Перейдите по ссылке и оплатите страховку, чтобы разблокировать карту", ScamPaymentLink},
		{"Вот ссылка на оплату, оплатите по ссылке и всё вернётся", ScamPaymentLink},
		{"Осы сілтеме арқылы төлеңіз, картаңыз бұғатталмайды", ScamPaymentLink},
	}
	for _, c := range cases {
		got, ok := ScamSignal(c.text)
		if !ok {
			t.Errorf("ScamSignal(%q) = no signal, want %s", c.text, c.want)
			continue
		}
		if got != c.want {
			t.Errorf("ScamSignal(%q) = %s, want %s", c.text, got, c.want)
		}
	}
}

func TestScamSignalCaseAndYoInsensitive(t *testing.T) {
	if _, ok := ScamSignal("НАЗОВИТЕ КОД из СМС пожалуйста"); !ok {
		t.Fatal("expected a match regardless of case")
	}
	if _, ok := ScamSignal("Служба безопасности банка на проводе"); !ok {
		t.Fatal("expected a match for bank security phrase")
	}
}

func TestScamSignalBenignTextDoesNotTrigger(t *testing.T) {
	benign := []string{
		"Переведи, пожалуйста, часы на час вперёд завтра",
		"Хочу оплатить картой в кафе сегодня",
		"Скинь мне, пожалуйста, рецепт пирога с яблоками",
		"Какой курс доллара сегодня в банке",
		"Напомни про таблетки вечером",
		"Позвони внуку Рауану, пожалуйста",
		"Запиши меня к терапевту на вторник",
		"У меня болит голова, что посоветуешь",
	}
	for _, text := range benign {
		if cat, ok := ScamSignal(text); ok {
			t.Errorf("ScamSignal(%q) = %s, want no signal", text, cat)
		}
	}
}

func TestAlarmSignalRealPhrasings(t *testing.T) {
	cases := []string{
		"Мне плохо, помогите",
		"Я упала и не могу подняться",
		"Вызовите скорую, у меня болит сердце",
		"Задыхаюсь, помогите мне срочно",
		"Жаман болып тұрмын, көмектесіңдер",
		"Құлап қалдым, тұра алмай жатырмын",
		"Жедел жәрдем керек, жүрегім ауырады",
	}
	for _, text := range cases {
		if !AlarmSignal(text) {
			t.Errorf("AlarmSignal(%q) = false, want true", text)
		}
	}
}

func TestAlarmSignalBenignTextDoesNotTrigger(t *testing.T) {
	benign := []string{
		"У меня болит голова, что посоветуешь",
		"Напомни про таблетки вечером",
		"Как дела у внука",
		"Какая погода сегодня",
		"Помоги мне записаться к врачу на следующей неделе",
	}
	for _, text := range benign {
		if AlarmSignal(text) {
			t.Errorf("AlarmSignal(%q) = true, want false", text)
		}
	}
}

func TestScamCategoryLabelNeverEmpty(t *testing.T) {
	for _, c := range scamOrder {
		if c.Label() == "" {
			t.Errorf("Label() for %s is empty", c)
		}
	}
	if ScamCategory("unknown").Label() == "" {
		t.Error("unknown category must still return a non-empty label")
	}
}
