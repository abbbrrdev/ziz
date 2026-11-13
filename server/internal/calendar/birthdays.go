package calendar

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/google"
)

// Birthday is the small, privacy-conscious part of a Google birthday event
// that Ziz needs. Google contact birthday events do not reliably disclose a
// birth year, so Birthday is MM-DD only.
type Birthday struct {
	Name     string `json:"name"`
	Birthday string `json:"birthday"`
}

var (
	errBirthdayGoogleUnavailable = errors.New("импорт дней рождения недоступен: Google Calendar не подключён")
	errBirthdayScopeMissing      = errors.New("импорт дней рождения недоступен: сначала подключи Google Calendar")
)

// ImportBirthdays reads birthday events only when explicitly called. It does
// not create a background sync and never writes anything to the calendar.
func (s *Service) ImportBirthdays(ctx context.Context, handle string) ([]Birthday, error) {
	if s == nil || s.Google == nil || !s.Google.Connected(handle) {
		return nil, errBirthdayGoogleUnavailable
	}
	if !s.Google.HasScopes(handle, []string{google.ScopeCalendarEvents}) {
		return nil, errBirthdayScopeMissing
	}
	token, err := s.Google.Token(ctx, handle)
	if err != nil {
		return nil, fmt.Errorf("получить доступ к Google Calendar: %w", err)
	}
	return s.GoogleClient.ListBirthdays(ctx, token, s.now(), s.Loc)
}

// birthdayName strips the label Google adds to the summary but deliberately
// does not guess a person from an empty or unrelated title.
func birthdayName(summary string) string {
	summary = strings.TrimSpace(summary)
	for _, prefix := range []string{"Birthday: ", "День рождения: ", "День рождения ", "ДР: "} {
		if rest, ok := strings.CutPrefix(summary, prefix); ok {
			return strings.TrimSpace(rest)
		}
	}
	return summary
}
