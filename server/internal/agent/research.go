package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/research"
)

// ResearchActions is implemented by internal/app's research manager
// (задача 34). Start returns almost immediately — the actual plan→search→
// read→report pipeline runs in the background and delivers its result
// (short chat summary + .docx via задача 30's doc_create) later, same
// "started now, reported later" shape as internal/task's long-running work.
type ResearchActions interface {
	Start(ctx context.Context, owner string, req research.Request) error
}

func (a *Agent) SetResearchActions(actions ResearchActions) {
	a.research = actions
	if _, exists := a.toolIndex["research_start"]; !exists {
		for _, t := range researchTools() {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

var errNoResearch = errors.New("[internal note — do not quote, reply in the user's language] deep research is off (needs ZIZ_RESEARCH=on)")

const researchStartDescription = `Запустить глубокое исследование темы в фоне: план из нескольких подвопросов,
по каждому — несколько веб-поисков и чтение нескольких страниц, затем отчёт со ссылками на источники. Используй,
когда человек просит именно ИССЛЕДОВАТЬ/СРАВНИТЬ/СОБРАТЬ ИНФОРМАЦИЮ по теме («исследуй рынок кофеен в Астане»,
«сравни 3 банка по ипотеке», «собери всё про визу в Корею») — не для простого быстрого вопроса (для него используй
обычный веб-поиск сама). topic — тема исследования, коротко. details — необязательные подробности/уточнения.
Инструмент возвращается почти сразу, САМО ИССЛЕДОВАНИЕ идёт в фоне и может занять несколько минут — ответь человеку
СРАЗУ коротко (например «Начал исследование, пришлю отчёт через пару минут») и НЕ жди результата здесь, не повторяй
вызов. Итоговый отчёт (.docx файл + короткий вывод) придёт отдельным сообщением позже, без твоего участия.`

func researchTools() []tool {
	return []tool{{
		def: claude.Tool{Name: "research_start", Description: researchStartDescription,
			InputSchema: schema(`{"type":"object","required":["topic"],"properties":{
				"topic":{"type":"string"},
				"details":{"type":"string"}}}`)},
		run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
			if a.research == nil {
				return nil, errNoResearch
			}
			var p struct{ Topic, Details string }
			if err := json.Unmarshal(in, &p); err != nil {
				return nil, err
			}
			if err := a.research.Start(ctx, tc.handle, research.Request{Topic: p.Topic, Details: p.Details}); err != nil {
				return nil, err
			}
			return map[string]any{"started": true}, nil
		},
	}}
}
