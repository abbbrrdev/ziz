package businessmode

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReportsScopesPeriodsAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{9}, 32)
	profiles, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{{OwnerID: 1, ConnectionID: "a", Name: "A", Permission: None}, {OwnerID: 2, ConnectionID: "b", Name: "B", Permission: None}} {
		if err = profiles.Put(p.OwnerID, p); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := OpenReports(dir, key, profiles)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Date(2026, 1, 5, 20, 59, 0, 0, loc)
	at := before.Add(time.Minute)
	for _, kind := range []string{"dialogue", "dialogue", "book", "handoff", "unanswered", "unanswered"} {
		q := ""
		if kind == "unanswered" {
			q = "где парковка?"
		}
		if err = reports.Record(1, "a", 77, kind, q, before); err != nil {
			t.Fatal(err)
		}
	}
	if err = reports.Record(2, "a", 77, "cancel", "", before); err == nil {
		t.Fatal("other tenant wrote event")
	}
	if _, ok, err := reports.Claim(1, "a", before); ok || err != nil {
		t.Fatal("early report", err)
	}
	result, ok, err := reports.Claim(1, "a", at)
	if !ok || err != nil || result.Dialogues != 1 || result.Bookings != 1 || result.Handoffs != 1 || len(result.Unanswered) != 1 || result.Unanswered[0].Count != 2 {
		t.Fatalf("bad report %+v %v %v", result, ok, err)
	}
	if err = reports.Record(1, "a", 88, "book", "", at); err != nil {
		t.Fatal(err)
	}
	reports, err = OpenReports(dir, key, profiles)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err = reports.Claim(1, "a", at); ok || err != nil {
		t.Fatal("duplicate after restart")
	}
	next, ok, err := reports.Claim(1, "a", at.AddDate(0, 0, 1))
	if !ok || err != nil || next.Dialogues != 1 || next.Bookings != 1 {
		t.Fatalf("next period: %+v %v %v", next, ok, err)
	}
	b, ok, err := reports.Claim(2, "b", at)
	if !ok || err != nil || b.Dialogues != 0 || b.Bookings != 0 {
		t.Fatal("tenant leaked")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "business_reports.json"))
	if err != nil || bytes.Contains(raw, []byte("парковка")) {
		t.Fatal("report not encrypted", err)
	}
	if err = reports.DeleteCompany(1, "a"); err != nil {
		t.Fatal(err)
	}
}
