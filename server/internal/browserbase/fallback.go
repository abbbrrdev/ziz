package browserbase

import (
	"context"
	"fmt"
)

// fetchPage is deliberately read-only. The page is untrusted data; this
// path never invokes a browser action or prepares a confirmation.
func (m *Manager) fetchPage(ctx context.Context, id, owner, taskID, site string, closeSession bool) {
	text, err := m.fetch(ctx, site)
	out := Outcome{ID: id, Owner: owner, TaskID: taskID}
	if err != nil {
		out.Err = fmt.Errorf("чтение страницы: %w", err)
	} else if reason := stopReason(text); reason != "" {
		out.Text, out.HandoffURL, out.Blocked = "Остановился: "+reason, site, true
	} else {
		out.Text = "Данные страницы (только чтение; действия не выполнялись):\n" + pageData(text)
	}
	m.finish(owner, out, closeSession)
}
