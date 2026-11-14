package helpers

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Template is one of the three starter mini-helpers Ziz can offer from a
// stated goal, before any custom fields are involved.
type Template struct {
	Kind         Kind
	Name, Icon   string
	Goal         string
	Instructions string // what Ziz says/asks at each check-in
	CheckinTimes []string
	Weekdays     []int // meal/focus: every day (nil); gym: picked by the person at create time
}

// StarterTemplates returns the three ready-made helpers in a fixed order —
// the model shows them, the person just picks one (or describes their own).
func StarterTemplates() []Template {
	return []Template{
		{
			Kind: Meal, Name: "Трекер питания", Icon: "🍽️",
			Goal:         "есть осознанно, без строгих норм и самокритики",
			Instructions: "Пришли фото тарелки или пару слов, что съел(а) — без осуждения, просто для себя.",
			CheckinTimes: []string{"13:00", "19:00"},
		},
		{
			Kind: Gym, Name: "Напарник по залу", Icon: "🏋️",
			Goal:         "регулярно ходить в зал",
			Instructions: "Сегодня по плану зал — сходил(а)?",
			CheckinTimes: []string{"19:00"},
			Weekdays:     []int{1, 3, 5}, // Mon/Wed/Fri — a sensible default, the person can change it later
		},
		{
			Kind: Focus, Name: "Фокус-спринты", Icon: "🎯",
			Goal:         "лучше концентрироваться",
			Instructions: "Готов(а) начать спринт 25/5? Напиши «старт», когда будешь готов(а), и «итог» в конце дня.",
			CheckinTimes: []string{"10:00", "15:00"},
		},
	}
}

const (
	maxNameLen  = 40
	maxGoalLen  = 160
	maxInstrLen = 300
	maxCheckins = 4
)

// ValidateCustom builds a Custom helper from free-form fields the model
// filled from a person's description — same spirit as sites: the model
// proposes, the server validates and clamps, never trusts raw input as-is.
func ValidateCustom(name, icon, goal, instructions string, checkinTimes []string, weekdays []int) (Helper, error) {
	name = strings.TrimSpace(name)
	goal = strings.TrimSpace(goal)
	instructions = strings.TrimSpace(instructions)
	icon = strings.TrimSpace(icon)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return Helper{}, fmt.Errorf("имя помощника нужно короче %d символов", maxNameLen)
	}
	if goal == "" || utf8.RuneCountInString(goal) > maxGoalLen {
		return Helper{}, fmt.Errorf("цель нужно короче %d символов", maxGoalLen)
	}
	if instructions == "" || utf8.RuneCountInString(instructions) > maxInstrLen {
		return Helper{}, fmt.Errorf("инструкция нужна и короче %d символов", maxInstrLen)
	}
	if icon == "" {
		icon = "✨"
	} else if utf8.RuneCountInString(icon) > 2 {
		return Helper{}, errors.New("иконка — один эмодзи")
	}
	if len(checkinTimes) == 0 {
		return Helper{}, errors.New("нужно хотя бы одно время чек-ина")
	}
	if len(checkinTimes) > maxCheckins {
		checkinTimes = checkinTimes[:maxCheckins]
	}
	cleanTimes := make([]string, 0, len(checkinTimes))
	seen := map[string]bool{}
	for _, t := range checkinTimes {
		t = strings.TrimSpace(t)
		if _, err := time.Parse("15:04", t); err != nil {
			return Helper{}, fmt.Errorf("время %q должно быть в формате HH:MM", t)
		}
		if !seen[t] {
			seen[t] = true
			cleanTimes = append(cleanTimes, t)
		}
	}
	var cleanDays []int
	for _, d := range weekdays {
		if d >= 0 && d <= 6 {
			cleanDays = append(cleanDays, d)
		}
	}
	return Helper{
		Kind: Custom, Name: name, Icon: icon, Goal: goal, Instructions: instructions,
		CheckinTimes: cleanTimes, Weekdays: cleanDays,
	}, nil
}
