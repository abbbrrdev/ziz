package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/people"
)

var (
	birthdayNudgePrompt  = mustLoadPrompt("birthday.md")
	birthdaySystemPrompt = mustLoadPrompt("birthday_system.md")
)

// BirthdayNudge turns trusted structured preferences into a short proactive
// note. It deliberately has no tools and no conversation history: a birthday
// reminder must never place an order or make factual claims about availability
// or price on its own.
func (a *Agent) BirthdayNudge(ctx context.Context, reminder people.Reminder) (string, error) {
	if a == nil || a.llm == nil {
		return "", errors.New("модель для напоминания недоступна")
	}
	when := fmt.Sprintf("через %d дн.", reminder.Days)
	switch reminder.Days {
	case 7:
		when = "через неделю"
	case 1:
		when = "завтра"
	case 0:
		when = "сегодня"
	}
	p := reminder.Person
	prompt := fmt.Sprintf(birthdayNudgePrompt, p.Name, birthdayWords(p.Birthday), when, strings.Join(p.Likes, ", "), p.Notes)
	resp, err := a.llm.Create(ctx, claude.Request{
		MaxTokens: 300,
		System:    []claude.Block{{Type: "text", Text: birthdaySystemPrompt}},
		Messages:  []claude.Message{claude.UserText(prompt)},
	})
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(resp.Text())
	if text == "" {
		return "", errors.New("модель вернула пустое напоминание о дне рождения")
	}
	return text, nil
}
