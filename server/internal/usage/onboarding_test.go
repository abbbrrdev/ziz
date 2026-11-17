package usage

import (
	"context"
	"testing"
	"time"
)

func TestSummaryCountsNewUsersBySource(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	r := testRecorder(t, now, 0)
	for _, source := range []string{"invite", "invite", "waitlist", "open"} {
		if _, err := r.RecordContext(With(context.Background(), "tg:"+source+string(rune(len(source))), FeatureNewUser), Event{Provider: "ziz", Requests: 1, NewUserSource: source}); err != nil {
			t.Fatal(err)
		}
	}
	report, err := r.Summary(1, now)
	if err != nil || report.NewUsers != 4 || len(report.NewUsersBySource) != 3 {
		t.Fatalf("report = %#v err=%v", report, err)
	}
	if report.NewUsersBySource[0] != (Count{Name: "invite", Value: 2}) {
		t.Fatalf("sources = %#v", report.NewUsersBySource)
	}
}
