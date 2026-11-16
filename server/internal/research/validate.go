package research

import (
	"encoding/json"
	"fmt"
	"strings"
)

func validatePlan(raw json.RawMessage) error {
	var p plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("невалидный JSON: %w", err)
	}
	if len(p.Subquestions) < MinSubquestions || len(p.Subquestions) > MaxSubquestions {
		return fmt.Errorf("%d подвопросов, нужно от %d до %d", len(p.Subquestions), MinSubquestions, MaxSubquestions)
	}
	for i, sq := range p.Subquestions {
		if strings.TrimSpace(sq.Question) == "" {
			return fmt.Errorf("подвопрос %d: нет текста", i+1)
		}
		if len(sq.Queries) == 0 {
			return fmt.Errorf("подвопрос %d: нет поисковых запросов", i+1)
		}
	}
	return nil
}

func validateAnswer(raw json.RawMessage) error {
	var a subanswer
	if err := json.Unmarshal(raw, &a); err != nil {
		return fmt.Errorf("невалидный JSON: %w", err)
	}
	if strings.TrimSpace(a.Answer) == "" {
		return fmt.Errorf("нет answer")
	}
	return nil
}

func validateSummary(raw json.RawMessage) error {
	var s summary
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("невалидный JSON: %w", err)
	}
	if strings.TrimSpace(s.Summary) == "" {
		return fmt.Errorf("нет summary")
	}
	if s.Table != nil {
		for i, row := range s.Table.Rows {
			if len(row) != len(s.Table.Headers) {
				return fmt.Errorf("строка таблицы %d: %d значений, а колонок %d", i+1, len(row), len(s.Table.Headers))
			}
		}
	}
	return nil
}
