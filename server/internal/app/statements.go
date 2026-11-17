package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/statements"
)

const statementConsentWindow = 30 * time.Minute

// statementManager keeps a parsed result only briefly in process memory. The
// durable statements.Store is touched exclusively after an explicit consent.
type statementManager struct {
	store *statements.Store
	now   func() time.Time

	mu      sync.Mutex
	pending map[string]pendingStatement
}

type pendingStatement struct {
	analysis statements.Analysis
	expires  time.Time
}

func newStatementManager(store *statements.Store, loc *time.Location) *statementManager {
	return &statementManager{
		store: store,
		now: func() time.Time {
			return time.Now().In(loc)
		},
		pending: make(map[string]pendingStatement),
	}
}

func (m *statementManager) incoming(ctx context.Context, r router, owner string, pdf []byte) {
	analysis, err := statements.ParsePDF(pdf, m.now())
	if err != nil {
		_ = r.Send(ctx, owner, statementErrorText(err))
		return
	}
	if len(analysis.Subscriptions) > 0 {
		m.mu.Lock()
		m.pending[owner] = pendingStatement{analysis: analysis, expires: m.now().Add(statementConsentWindow)}
		m.mu.Unlock()
	}
	_ = r.Send(ctx, owner, statements.Format(analysis))
}

func statementErrorText(err error) string {
	switch {
	case errors.Is(err, statements.ErrNoText):
		return "Не смог прочитать текст в этой PDF-выписке — похоже, это скан. Пришли выписку с выделяемым текстом или экспорт из банка."
	case errors.Is(err, statements.ErrNoTransactions):
		return "Текст в выписке прочитал, но строки списаний не узнал. Попробуй экспорт PDF из приложения банка за несколько месяцев."
	default:
		return "Не смог разобрать эту выписку. Пришли PDF-выписку из банка с выделяемым текстом."
	}
}

// HandleText owns the consent language so the LLM never sees a bank-summary
// payload and cannot save it merely from a vague affirmative answer.
func (m *statementManager) HandleText(ctx context.Context, r router, owner, text string) bool {
	normalized := strings.ToLower(strings.Join(strings.Fields(text), " "))
	switch {
	case asksToRememberStatements(normalized):
		pending, ok := m.takePending(owner)
		if !ok {
			_ = r.Send(ctx, owner, "Список уже не держу. Пришли PDF-выписку ещё раз, а потом напиши «запомни подписки».")
			return true
		}
		if err := m.store.Remember(owner, pending.Subscriptions); err != nil {
			_ = r.Send(ctx, owner, "Не смог сохранить список подписок. Попробуй ещё раз чуть позже.")
			return true
		}
		_ = r.Send(ctx, owner, "Запомнил только список подписок — без PDF, операций, карт и счетов.")
		return true
	case strings.Contains(normalized, "мои подписк") || strings.Contains(normalized, "покажи подписк"):
		subs := m.store.List(owner)
		if len(subs) == 0 {
			_ = r.Send(ctx, owner, "Сохранённых подписок пока нет. Пришли PDF-выписку, а после разбора напиши «запомни подписки».")
			return true
		}
		text := strings.Replace(statements.Format(statements.Analysis{Subscriptions: subs}), "Саму выписку и операции не храню. Если хочешь оставить только этот список, напиши «запомни подписки».", "Это сохранённый список. Если захочешь удалить его, напиши «забудь подписки».", 1)
		_ = r.Send(ctx, owner, text)
		return true
	case strings.Contains(normalized, "забудь подписк") || strings.Contains(normalized, "удали подписк"):
		forgotten, err := m.store.Forget(owner)
		if err != nil {
			_ = r.Send(ctx, owner, "Не смог удалить сохранённый список. Попробуй ещё раз чуть позже.")
			return true
		}
		if forgotten {
			_ = r.Send(ctx, owner, "Удалил сохранённый список подписок.")
		} else {
			_ = r.Send(ctx, owner, "Сохранённого списка подписок у меня нет.")
		}
		return true
	default:
		return false
	}
}

func asksToRememberStatements(text string) bool {
	return strings.Contains(text, "запомни подписк") || strings.Contains(text, "сохрани подписк")
}

func (m *statementManager) takePending(owner string) (statements.Analysis, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, ok := m.pending[owner]
	delete(m.pending, owner)
	if !ok || !m.now().Before(pending.expires) {
		return statements.Analysis{}, false
	}
	return pending.analysis, true
}

func (a *app) incomingStatement(ctx context.Context, d *dispatcher, r router, handle string, pdf []byte, identities ...string) {
	if a.statements == nil || !a.allowed(d, r, handle, "", identities) {
		return
	}
	stop := showTyping(ctx, r, handle)
	a.statements.incoming(ctx, r, handle, pdf)
	stop()
}
