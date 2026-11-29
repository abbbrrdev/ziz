package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
)

func companyReportText(r businessmode.DailyReport, langs ...string) string {
	lang := "ru"
	if len(langs) > 0 {
		lang = langs[0]
	}
	var b strings.Builder
	b.WriteString(i18n.T(lang, "business_flow.report", r.Date, r.Dialogues, r.Bookings, r.Reschedules, r.Cancellations, r.Handoffs))
	if len(r.Unanswered) > 0 {
		b.WriteString(i18n.T(lang, "business_flow.report_unanswered"))
		for _, q := range r.Unanswered {
			fmt.Fprintf(&b, "\n• %s (%d)", q.Question, q.Count)
		}
	}
	return b.String()
}

// companyReports is called at startup and on the existing minute ticker.
// Claim persists before sending to avoid duplicate reports after a crash.
func (m *businessManager) companyReports(ctx context.Context, reports *businessmode.Reports, now time.Time) {
	for _, p := range m.profiles.Profiles() {
		conn, ok := m.store.Connection(p.ConnectionID)
		if !ok || !conn.Enabled || conn.UserID != p.OwnerID || conn.UserChatID == 0 {
			continue
		}
		report, due, err := reports.Claim(p.OwnerID, p.ConnectionID, now)
		if err != nil {
			m.a.log.Warn("business report claim failed", "err", err)
			continue
		}
		if !due {
			continue
		}
		if err = m.tg.Send(ctx, conn.UserChatID, companyReportText(report, m.companyOwnerLang(p.OwnerID))); err != nil {
			m.a.log.Warn("business report delivery failed", "err", err)
		}
	}
}
