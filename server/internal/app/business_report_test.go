package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/businessmode"
)

func TestCompanyReportSentOncePerDay(t *testing.T) {
	m, calls, cleanup := newTelegramBusinessTest(t, "live", "", true)
	defer cleanup()
	var err error
	m.profiles, err = businessmode.Open(m.a.cfg.DataDir, m.a.cfg.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.profiles.Put(42, businessmode.Profile{OwnerID: 42, ConnectionID: "connection-1", Name: "Salon", Permission: businessmode.None}); err != nil {
		t.Fatal(err)
	}
	reports, err := businessmode.OpenReports(m.a.cfg.DataDir, m.a.cfg.SecretKey, m.profiles)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	now := time.Date(2026, 2, 1, 21, 0, 0, 0, loc)
	if err = reports.Record(42, "connection-1", 77, "book", "", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	m.companyReports(context.Background(), reports, now)
	m.companyReports(context.Background(), reports, now.Add(time.Minute))
	if len(*calls) != 1 || (*calls)[0].body["chat_id"] != float64(42) || !strings.Contains((*calls)[0].body["text"].(string), "Записей: 1") {
		t.Fatalf("report = %#v", *calls)
	}
}
