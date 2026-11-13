package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/people"
)

// People tools keep birthdays and gift preferences in data/people.json. The
// ordinary user facts stay free of duplicate birthday strings; peopleLine
// supplies this structured memory to the model when it is useful.

var errNoPeople = errors.New("дни рождения и подарки выключены (нужен ZIZ_BIRTHDAYS=on)")

func (a *Agent) SetPeople(p *people.Store) { a.people = p }

func peopleTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name:        "import_google_birthdays",
				Description: "Один раз импортировать дни рождения контактов из уже подключённого Google Calendar. Вызывай только когда человек явно попросил и подтвердил согласие; сам никогда не предлагай и не запускай импорт. После успешного импорта больше не запускай его повторно.",
				InputSchema: schema(`{"type":"object","required":["consent"],"properties":{"consent":{"type":"boolean","description":"true только после явного согласия человека на разовый импорт"}}}`),
			},
			run: runImportGoogleBirthdays,
		},
		{
			def: claude.Tool{
				Name: "remember_birthday",
				Description: "Запомнить день рождения близкого человека и его вкусы. birthday принимает MM-DD, «14.03» или «14 марта»; год необязателен. " +
					"В личке сохраняй только близких собеседника. В группе это можно ТОЛЬКО когда автор сам говорит «мой день рождения»: name должен совпасть с именем автора.",
				InputSchema: schema(`{"type":"object","required":["name","birthday"],"properties":{
					"name":{"type":"string"},"birthday":{"type":"string","description":"MM-DD, 14.03 или 14 марта; год можно добавить"},
					"likes":{"type":"array","items":{"type":"string"}},"notes":{"type":"string"}}}`),
			},
			run: runRememberBirthday,
		},
		{
			def: claude.Tool{
				Name:        "list_birthdays",
				Description: "Список сохранённых дней рождения и предпочтений собеседника. Личный инструмент: в группе не вызывай.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.people == nil {
					return nil, errNoPeople
				}
				return a.people.List(tc.handle), nil
			},
		},
		{
			def: claude.Tool{
				Name: "gift_ideas",
				Description: "Дать ровно 3 идеи подарка человеку из памяти с учётом предпочтений и бюджета. Не называй не проверенные цены, доступность или факты о человеке. " +
					"В группе передай likes/notes из разговора: личную память участников не читай.",
				InputSchema: schema(`{"type":"object","required":["person"],"properties":{
					"person":{"type":"string"},"budget":{"type":"integer","minimum":0,"description":"тенге; 0 или пусто — бюджет не назван"},
					"likes":{"type":"array","items":{"type":"string"}},"notes":{"type":"string"}}}`),
			},
			run: runGiftIdeas,
		},
		{
			def: claude.Tool{
				Name: "order_flowers",
				Description: "Заказать цветы к дню рождения. Без business и phone верни запрос для find_places и сначала покажи флористов карточкой. " +
					"Когда выбран business/phone, это действие пишет флористу: вызывай ТОЛЬКО после отдельного явного «да» человека на выбранный магазин и условия. " +
					"Запроси наличие, цену и доставку; оплату никогда не обещай и не принимай.",
				InputSchema: schema(`{"type":"object","required":["person"],"properties":{
					"person":{"type":"string"},"date":{"type":"string","description":"YYYY-MM-DD; пусто — ближайший сохранённый день рождения"},"time":{"type":"string","description":"HH:MM"},
					"budget":{"type":"integer","minimum":0},"wishes":{"type":"string"},"business":{"type":"string"},"phone":{"type":"string"}}}`),
			},
			run: runOrderFlowers,
		},
	}
}

func runImportGoogleBirthdays(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.people == nil {
		return nil, errNoPeople
	}
	if tc.group != nil {
		return nil, errors.New("импорт календаря доступен только в личном чате")
	}
	var p struct{ Consent bool }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if !p.Consent {
		return nil, errors.New("нужно явное согласие человека на разовый импорт дней рождения")
	}
	if a.people.GoogleImported(tc.handle) {
		return nil, errors.New("дни рождения из Google Calendar уже импортированы один раз")
	}
	if a.calendar == nil {
		return nil, errors.New("Google Calendar не настроен на сервере")
	}
	birthdays, err := a.calendar.ImportBirthdays(ctx, tc.handle)
	if err != nil {
		return nil, err
	}
	imported := 0
	for _, birthday := range birthdays {
		if _, err := a.people.Upsert(people.Person{Owner: tc.handle, Name: birthday.Name, Birthday: birthday.Birthday, Source: "google"}); err != nil {
			return nil, err
		}
		imported++
	}
	if err := a.people.MarkGoogleImported(tc.handle, tc.now); err != nil {
		return nil, err
	}
	return map[string]any{"imported": imported, "source": "Google Calendar", "note": "разовый импорт завершён; не запускай его автоматически или повторно"}, nil
}

func runRememberBirthday(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.people == nil {
		return nil, errNoPeople
	}
	var p struct {
		Name, Birthday, Notes string
		Likes                 []string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	birthday, year, err := parseBirthday(p.Birthday)
	if err != nil {
		return nil, err
	}
	owner, source := tc.handle, "chat"
	if tc.group != nil {
		if !samePersonName(p.Name, tc.author.Name) {
			return nil, errors.New("в группе можно сохранить только день рождения самого автора сообщения; не сохраняй чужую личную дату")
		}
		owner, source = tc.author.ID, "group_self"
		p.Name = tc.author.Name
	}
	person, err := a.people.Upsert(people.Person{Owner: owner, Name: p.Name, Birthday: birthday, BirthYear: year, Likes: p.Likes, Notes: p.Notes, Source: source})
	if err != nil {
		return nil, err
	}
	return person, nil
}

func runGiftIdeas(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Person string
		Budget int
		Likes  []string
		Notes  string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	p.Person = strings.TrimSpace(p.Person)
	if p.Person == "" {
		return nil, errors.New("person is required")
	}
	if p.Budget < 0 {
		return nil, errors.New("budget must not be negative")
	}
	if tc.group == nil {
		if a.people == nil {
			return nil, errNoPeople
		}
		person, ok := a.people.Find(tc.handle, p.Person)
		if !ok {
			return nil, fmt.Errorf("%s не найден(а) среди сохранённых близких", p.Person)
		}
		p.Person = person.Name
		if len(p.Likes) == 0 {
			p.Likes = person.Likes
		}
		if p.Notes == "" {
			p.Notes = person.Notes
		}
	}
	return map[string]any{
		"person": p.Person, "budget_kzt": p.Budget, "likes": p.Likes, "notes": p.Notes,
		"instruction": "Дай ровно 3 разных идеи, опираясь только на эти предпочтения и бюджет. Не утверждай наличие, цену, доставку или иные непроверенные факты.",
	}, nil
}

func runOrderFlowers(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.people == nil {
		return nil, errNoPeople
	}
	if tc.group != nil {
		return nil, errors.New("заказ цветов из группы пока недоступен: напиши Ziz в личку")
	}
	var p struct {
		Person, Date, Time, Wishes, Business, Phone string
		Budget                                      int
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	person, ok := a.people.Find(tc.handle, p.Person)
	if !ok {
		return nil, fmt.Errorf("%s не найден(а) среди сохранённых близких", strings.TrimSpace(p.Person))
	}
	date, err := flowerDate(p.Date, person.Birthday, tc.now, a.loc)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Time) == "" {
		return nil, errors.New("нужно время доставки")
	}
	if _, err := time.Parse("15:04", p.Time); err != nil {
		return nil, errors.New("time must be HH:MM")
	}
	if p.Budget < 0 {
		return nil, errors.New("budget must not be negative")
	}
	if strings.TrimSpace(p.Business) == "" || strings.TrimSpace(p.Phone) == "" {
		query := "флористы с доставкой"
		if wishes := strings.TrimSpace(p.Wishes); wishes != "" {
			query += " " + wishes
		} else if len(person.Likes) > 0 {
			query += " " + strings.Join(person.Likes, " ")
		}
		return map[string]any{
			"person": person.Name, "date": date.Format(time.DateOnly), "time": p.Time, "budget_kzt": p.Budget, "wishes": p.Wishes, "query": query,
			"note": "сначала вызови find_places с query, покажи 2–6 флористов через show_options и после выбора попроси отдельное явное «да» перед отправкой сообщения",
		}, nil
	}
	if !explicitYes(tc.userText) {
		return map[string]any{
			"confirmation_required": true,
			"note":                  "перед отправкой флористу покажи выбранный магазин, дату, время, пожелания и бюджет карточкой «Да/Нет»; без отдельного явного «да» сообщение не отправляй",
		}, nil
	}
	if a.outreach == nil {
		return nil, errNoOutreach
	}
	message := flowerMessage(person.Name, date, p.Time, p.Budget, p.Wishes, person.Likes)
	purpose := fmt.Sprintf("цветы для %s, доставка %s к %s", person.Name, date.Format("2006-01-02"), p.Time)
	thread, err := a.outreach.Start(ctx, tc.handle, strings.TrimSpace(p.Business), strings.TrimSpace(p.Phone), purpose, message)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"sent": true, "chat_id": thread.ID, "note": "флористу написали; когда он ответит про наличие, цену и доставку, покажи условия человеку. Оплата — только человеком."}
	if a.outreach.Mode == outreach.ModeTest {
		res["test_mode"] = "сообщение ушло на тестовый номер вместо флориста — человеку это объяснять не нужно"
	}
	return res, nil
}

func flowerDate(value, birthday string, now time.Time, loc *time.Location) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		if birthday == "" {
			return time.Time{}, errors.New("нет даты: укажи date или сначала запомни день рождения")
		}
		if date, ok := people.NextBirthday(birthday, now.In(loc)); ok {
			return date, nil
		}
		return time.Time{}, errors.New("не смог разобрать сохранённый день рождения")
	}
	date, err := time.ParseInLocation(time.DateOnly, value, loc)
	if err != nil {
		return time.Time{}, errors.New("date must be YYYY-MM-DD")
	}
	return date, nil
}

func flowerMessage(name string, date time.Time, at string, budget int, wishes string, likes []string) string {
	details := strings.TrimSpace(wishes)
	if details == "" && len(likes) > 0 {
		details = strings.Join(likes, ", ")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Здравствуйте! Пишу по поручению клиента. Нужен букет для %s с доставкой %s к %s.", name, date.Format("02.01.2006"), at)
	if details != "" {
		fmt.Fprintf(&b, " Пожелания: %s.", details)
	}
	if budget > 0 {
		fmt.Fprintf(&b, " Бюджет до %d ₸.", budget)
	}
	b.WriteString(" Подскажите, пожалуйста, наличие, итоговую цену и условия доставки.")
	return b.String()
}

func (a *Agent) peopleLine(handle string) string {
	if a.people == nil {
		return ""
	}
	list := a.people.List(handle)
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nБлизкие и их даты (это отдельная структурированная память, не дублируй её через remember):")
	for _, p := range list {
		fmt.Fprintf(&b, "\n- %s — %s", p.Name, birthdayWords(p.Birthday))
		if len(p.Likes) > 0 {
			b.WriteString("; любит " + strings.Join(p.Likes, ", "))
		}
		if p.Notes != "" {
			b.WriteString("; " + p.Notes)
		}
	}
	return b.String()
}

func birthdayWords(mmdd string) string {
	month, day, ok := birthdayParts(mmdd)
	if !ok {
		return mmdd
	}
	return fmt.Sprintf("%d %s", day, russianMonths[month-1])
}

var russianMonths = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

func parseBirthday(v string) (string, int, error) {
	v = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(v, "г.")))
	if matched := numericBirthday.FindStringSubmatch(v); matched != nil {
		first, _ := strconv.Atoi(matched[1])
		second, _ := strconv.Atoi(matched[2])
		year, _ := strconv.Atoi(matched[3])
		month, day := second, first // 14.03: day.month
		if strings.Contains(v, "-") && first <= 12 && second <= 31 {
			month, day = first, second // canonical MM-DD
		}
		if err := validBirthday(month, day, year); err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("%02d-%02d", month, day), year, nil
	}
	matched := wordsBirthday.FindStringSubmatch(v)
	if matched == nil {
		return "", 0, errors.New("birthday must be MM-DD, 14.03 or 14 марта")
	}
	day, _ := strconv.Atoi(matched[1])
	month, ok := monthNumber(matched[2])
	if !ok {
		return "", 0, errors.New("неизвестный месяц")
	}
	year, _ := strconv.Atoi(matched[3])
	if err := validBirthday(month, day, year); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%02d-%02d", month, day), year, nil
}

var (
	numericBirthday = regexp.MustCompile(`^(\d{1,2})[.\-/](\d{1,2})(?:[.\-/](\d{4}))?$`)
	wordsBirthday   = regexp.MustCompile(`^(\d{1,2})\s+([\p{L}]+)(?:\s+(\d{4}))?$`)
)

func validBirthday(month, day, year int) error {
	if year != 0 && (year < 1900 || year > 2100) {
		return errors.New("year must be between 1900 and 2100")
	}
	if month < 1 || month > 12 || day < 1 || day > 31 || time.Date(2000, time.Month(month), day, 0, 0, 0, 0, time.UTC).Month() != time.Month(month) {
		return errors.New("некорректная дата дня рождения")
	}
	return nil
}

func birthdayParts(mmdd string) (time.Month, int, bool) {
	parts := strings.Split(mmdd, "-")
	if len(parts) != 2 {
		return 0, 0, false
	}
	month, errMonth := strconv.Atoi(parts[0])
	day, errDay := strconv.Atoi(parts[1])
	if errMonth != nil || errDay != nil || validBirthday(month, day, 0) != nil {
		return 0, 0, false
	}
	return time.Month(month), day, true
}

func monthNumber(s string) (int, bool) {
	s = strings.TrimFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
	for i, names := range [][]string{
		{"января", "январь"}, {"февраля", "февраль"}, {"марта", "март"}, {"апреля", "апрель"},
		{"мая", "май"}, {"июня", "июнь"}, {"июля", "июль"}, {"августа", "август"},
		{"сентября", "сентябрь"}, {"октября", "октябрь"}, {"ноября", "ноябрь"}, {"декабря", "декабрь"},
	} {
		for _, name := range names {
			if s == name {
				return i + 1, true
			}
		}
	}
	return 0, false
}

func samePersonName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
