package recipe

import (
	"regexp"
	"strings"
)

var (
	emailPattern   = regexp.MustCompile(`(?i)\b[\w.+-]+@[\w.-]+\.[a-z]{2,}\b`)
	phonePattern   = regexp.MustCompile(`(?i)(?:\+?7|8)[\s()\-]*\d(?:[\s()\-]*\d){8,}`)
	addressPattern = regexp.MustCompile(`(?i)(?:ул(?:ица)?\.?|пр(?:оспект)?\.?|пр-т|бульвар|пер(?:еулок)?\.?|дом|кв(?:артира)?\.?)\s*(?:[а-яёa-z.-]+\s+){0,4}\d+`)
	namePattern    = regexp.MustCompile(`(?i)(?:меня\s+зовут|мо[её]\s+имя|телефон\s+|почта\s+|адрес\s+)`)
	dangerPattern  = regexp.MustCompile(`(?i)(?:отправ(?:ь|ляй|ить)|напиш(?:и|и?те|ь)|позвон(?:и|ить)|заброн(?:ируй|ировать)|купи(?:ть|)|оплат(?:и|ить)|удали(?:ть|)|закаж(?:и|ть))`)
)

// SafetyIssues catches clear identifiers and actions that cannot belong in a
// reusable public recipe. The agent additionally asks the model to review
// ambiguous wording before it queues a recipe for moderation.
func SafetyIssues(text string) []string {
	text = strings.TrimSpace(text)
	var issues []string
	if emailPattern.MatchString(text) {
		issues = append(issues, "почта")
	}
	if phonePattern.MatchString(text) {
		issues = append(issues, "телефон")
	}
	if addressPattern.MatchString(text) {
		issues = append(issues, "адрес")
	}
	if namePattern.MatchString(text) {
		issues = append(issues, "личные данные")
	}
	if dangerPattern.MatchString(text) {
		issues = append(issues, "опасное действие")
	}
	return issues
}
