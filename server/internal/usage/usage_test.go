package usage

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

func testRecorder(t *testing.T, now time.Time, limit float64) *Recorder {
	t.Helper()
	r, err := Open(t.TempDir(), Options{SecretKey: make([]byte, 32), Enabled: true, Location: time.UTC, DailyLimitUSD: limit, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRecordHashesUserAndNeverWritesMessageText(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	r := testRecorder(t, now, 0)
	ctx := With(context.Background(), "tg:very-secret-handle", FeatureChat)
	if _, err := r.RecordContext(ctx, Event{Provider: "openai", Model: "gpt-6-luna", Requests: 1, InputTokens: 100, OutputTokens: 50}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(r.dir, "2026-11.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	file := string(b)
	if strings.Contains(file, "very-secret-handle") || strings.Contains(file, "сообщение пользователя") {
		t.Fatalf("usage file leaked content: %q", file)
	}
	if strings.Contains(file, HashUser("tg:very-secret-handle")) || strings.Contains(file, `"feature":"chat"`) {
		t.Fatalf("usage event is not encrypted: %q", file)
	}
}

func TestWrappedFakeModelRecordsProviderUsage(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	r := testRecorder(t, now, 0)
	model := WrapModel(fakeModel{in: 123, out: 45}, r, "openai", "gpt-6-luna")
	if _, err := model.Create(With(context.Background(), "tg:1", FeatureDocs), claude.Request{}); err != nil {
		t.Fatal(err)
	}
	report, err := r.Summary(1, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Events != 1 || len(report.ByFeature) != 1 || report.ByFeature[0].Name != FeatureDocs {
		t.Fatalf("unexpected model report: %#v", report)
	}
}

func TestSummaryAggregatesDaysFeaturesProvidersAndTopUsers(t *testing.T) {
	now := time.Date(2026, 11, 17, 17, 0, 0, 0, time.UTC)
	r := testRecorder(t, now, 0)
	entries := []struct {
		at, owner, feature string
		requests           int64
	}{
		{"2026-11-16T12:00:00Z", "tg:one", FeatureSearch, 3},
		{"2026-11-17T09:00:00Z", "tg:one", FeatureSearch, 2},
		{"2026-11-17T10:00:00Z", "tg:two", FeatureResearch, 1},
	}
	for _, entry := range entries {
		at, _ := time.Parse(time.RFC3339, entry.at)
		if _, err := r.RecordContext(With(context.Background(), entry.owner, entry.feature), Event{At: at, Provider: "parallel", Model: "web_search", Requests: entry.requests}); err != nil {
			t.Fatal(err)
		}
	}
	report, err := r.Summary(2, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.TotalUSD != .006 || report.ActiveUserDays != 3 || report.TopUsers[0].Hash != HashUser("tg:one") {
		t.Fatalf("summary = %#v", report)
	}
	if !strings.Contains(report.String(), "Топ пользователей") || !strings.Contains(report.ShortString(), "Функции") {
		t.Fatalf("formatted report = %q / %q", report.String(), report.ShortString())
	}
}

func TestUnknownPriceWarnsOnceAndStaysZero(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	var log bytes.Buffer
	r, err := Open(t.TempDir(), Options{SecretKey: make([]byte, 32), Enabled: true, Location: time.UTC, Now: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(&log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		result, err := r.Record(Event{Provider: "new-provider", Model: "new-model", Requests: 1})
		if err != nil || result.Event.CostUSD != 0 {
			t.Fatalf("unknown price result = %#v, %v", result, err)
		}
	}
	if got := strings.Count(log.String(), "unknown price"); got != 1 {
		t.Fatalf("unknown price warnings = %d: %s", got, log.String())
	}
}

func TestEstimateUsesDiscountedCachedInputOnce(t *testing.T) {
	cost, unknown := Estimate(Event{Provider: "openai", Model: "gpt-6-luna", InputTokens: 1_000_000, CachedInput: 200_000, OutputTokens: 1_000_000})
	if unknown != "" || cost != .8*.05+.2*.005+.25 {
		t.Fatalf("estimate = %.9f, unknown %q", cost, unknown)
	}
}

func TestDailyLimitOnlyCrossesOnce(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	r := testRecorder(t, now, .002)
	alerts := 0
	r.SetLimitAlert(func(Event, float64) { alerts++ })
	for range 3 {
		if _, err := r.RecordContext(With(context.Background(), "tg:one", FeatureSearch), Event{Provider: "parallel", Model: "web_search", Requests: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if alerts != 1 {
		t.Fatalf("limit alerts = %d", alerts)
	}
}

func TestDeleteUserRemovesOnlyMatchingHash(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	r := testRecorder(t, now, 0)
	for _, owner := range []string{"tg:one", "tg:two"} {
		if _, err := r.RecordContext(With(context.Background(), owner, FeatureChat), Event{Provider: "openai", Model: "gpt-6-luna", Requests: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := r.DeleteUser("tg:one"); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if rows, err := r.EventsForUser("tg:one"); err != nil || len(rows) != 0 {
		t.Fatalf("deleted rows = %#v, %v", rows, err)
	}
	if rows, err := r.EventsForUser("tg:two"); err != nil || len(rows) != 1 {
		t.Fatalf("other rows = %#v, %v", rows, err)
	}
}

type fakeModel struct{ in, out int }

func (f fakeModel) Create(context.Context, claude.Request) (*claude.Response, error) {
	resp := &claude.Response{}
	resp.Usage.InputTokens, resp.Usage.OutputTokens = f.in, f.out
	return resp, nil
}
