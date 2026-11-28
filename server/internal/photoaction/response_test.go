package photoaction

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type responseModel struct {
	requests []claude.Request
	text     string
}

func (m *responseModel) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	m.requests = append(m.requests, req)
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: m.text}}}, nil
}

func TestResponseForeignMenu(t *testing.T) {
	const menu = "Напитки: чай — 500 иен; кофе — 600 иен"
	const description = "внутреннее описание классификатора"
	const answer = "Напитки:\nЧай — горячий напиток — 500 иен.\nКофе — горячий напиток — 600 иен.\nРекомендую чай или кофе."
	model := &responseModel{text: answer}
	classification := Classification{Kind: Foreign, Fields: Fields{
		Translation: menu, Recommendations: []string{"чай", "кофе"}, Description: description,
	}}
	if got := New(model).Response(context.Background(), classification, "ru"); got != answer {
		t.Fatalf("Response = %q, want %q", got, answer)
	}
	if len(model.requests) != 1 || len(model.requests[0].Messages) != 1 || len(model.requests[0].Messages[0].Content) != 1 {
		t.Fatalf("unexpected requests: %+v", model.requests)
	}
	input := model.requests[0].Messages[0].Content[0].Text
	for _, want := range []string{"User language: ru", menu, "чай", "кофе"} {
		if !strings.Contains(input, want) {
			t.Errorf("model input missing %q: %s", want, input)
		}
	}
	if strings.Contains(input, description) || strings.Contains(input, "description") {
		t.Errorf("model input contains classifier description: %s", input)
	}
}

func TestResponseRejectsWrongLanguageAndDescription(t *testing.T) {
	const description = "внутреннее описание классификатора"
	for _, tc := range []struct{ name, answer string }{
		{"english", "Drinks: tea, 500 yen."},
		{"japanese", "飲み物：お茶 500円"},
		{"description", "Меню: " + description},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &responseModel{text: tc.answer}
			classification := Classification{Kind: Foreign, Fields: Fields{Translation: "tea — 500 yen", Description: description}}
			if got := New(model).Response(context.Background(), classification, "ru"); got != "" {
				t.Errorf("Response = %q, want empty", got)
			}
		})
	}
}

func TestSafeResponseRejectsRussianForEnglish(t *testing.T) {
	if SafeResponse("Чай — 500", "en") {
		t.Fatal("wrong language accepted")
	}
}
