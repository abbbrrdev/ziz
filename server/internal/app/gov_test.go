package app

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/gov"
)

func TestGovDocumentRemindersThirtySevenAndOneDayOnce(t *testing.T) {
	a, _, _, d, sender := newTaskTestApp(t, &taskScriptedLLM{})
	s, err := gov.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a.govDocs = s
	expires := time.Date(2026, 12, 12, 0, 0, 0, 0, a.cfg.Location)
	if _, err := s.Add(gov.Document{Owner: "tg:1", Kind: gov.KindInsurance, ExpiresOn: expires, Make: "Toyota", Model: "Camry", Plate: "123ABC01"}); err != nil {
		t.Fatal(err)
	}
	for _, days := range []int{30, 7, 1} {
		now := expires.AddDate(0, 0, -days).Add(12 * time.Hour)
		a.clock = func() time.Time { return now }
		a.tickGovDocuments(context.Background(), d)
		got := waitForSent(t, sender, 1)
		if !strings.Contains(got[len(got)-1], "осталось "+strconv.Itoa(days)+" дн.") {
			t.Fatalf("%d-day reminder = %v", days, got)
		}
		a.tickGovDocuments(context.Background(), d)
		time.Sleep(30 * time.Millisecond)
		if repeated := sender.snapshot(); len(repeated) != len(got) {
			t.Fatalf("%d-day reminder repeated: %v", days, repeated)
		}
	}
}
