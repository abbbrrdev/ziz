package pending

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func args(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCreateAndResolveApprove(t *testing.T) {
	s := openTest(t)
	a, _, err := s.Create("tg:1", "email_send_draft", "", args(t, map[string]string{"draft_id": "d1"}), "Письмо Асель: «Привет»")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == "" || a.ExpiresAt.Sub(a.CreatedAt) != TTL {
		t.Fatalf("bad action: %+v", a)
	}
	settled, err := s.Resolve(a.ID, "tg:1", true)
	if err != nil {
		t.Fatal(err)
	}
	if settled.Decision != DecisionApproved {
		t.Fatalf("decision = %q", settled.Decision)
	}
	if string(settled.Args) != string(a.Args) || settled.Summary != a.Summary {
		t.Fatalf("args/summary changed on resolve: %+v", settled)
	}
}

func TestResolveRejected(t *testing.T) {
	s := openTest(t)
	a, _, _ := s.Create("tg:1", "contact_business", "", args(t, map[string]string{"business": "X"}), "Написать X")
	settled, err := s.Resolve(a.ID, "tg:1", false)
	if err != nil {
		t.Fatal(err)
	}
	if settled.Decision != DecisionRejected {
		t.Fatalf("decision = %q", settled.Decision)
	}
}

func TestResolveTwiceFails(t *testing.T) {
	s := openTest(t)
	a, _, _ := s.Create("tg:1", "contact_business", "", args(t, 1), "X")
	if _, err := s.Resolve(a.ID, "tg:1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(a.ID, "tg:1", true); err != ErrResolved {
		t.Fatalf("second approve: err = %v, want ErrResolved", err)
	}
	if _, err := s.Resolve(a.ID, "tg:1", false); err != ErrResolved {
		t.Fatalf("second resolve (reject): err = %v, want ErrResolved", err)
	}
}

func TestResolveWrongOwner(t *testing.T) {
	s := openTest(t)
	a, _, _ := s.Create("tg:1", "contact_business", "", args(t, 1), "X")
	if _, err := s.Resolve(a.ID, "tg:2", true); err != ErrForbidden {
		t.Fatalf("err = %v, want ErrForbidden", err)
	}
	// The real owner can still resolve it afterwards.
	if _, err := s.Resolve(a.ID, "tg:1", true); err != nil {
		t.Fatal(err)
	}
}

func TestResolveNotFound(t *testing.T) {
	s := openTest(t)
	if _, err := s.Resolve("missing", "tg:1", true); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestResolveExpired(t *testing.T) {
	s := openTest(t)
	start := time.Now()
	s.now = func() time.Time { return start }
	a, _, _ := s.Create("tg:1", "contact_business", "", args(t, 1), "X")
	s.now = func() time.Time { return start.Add(TTL + time.Minute) }
	if _, err := s.Resolve(a.ID, "tg:1", true); err != ErrExpired {
		t.Fatalf("err = %v, want ErrExpired", err)
	}
}

// TestCreateSupersedesSameOwnerKind covers rule #3: changing the arguments
// (a new Create for the same owner+kind) must burn the previous card rather
// than let it still approve the old arguments.
func TestCreateSupersedesSameOwnerKind(t *testing.T) {
	s := openTest(t)
	first, _, _ := s.Create("tg:1", "contact_business", "", args(t, map[string]string{"business": "A"}), "Написать A")
	if err := s.BindBatch(first.ID, "batch-a"); err != nil {
		t.Fatal(err)
	}
	second, superseded, err := s.Create("tg:1", "contact_business", "", args(t, map[string]string{"business": "B"}), "Написать B")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatal("expected a new id")
	}
	if len(superseded) != 1 || superseded[0] != "batch-a" {
		t.Fatalf("superseded batch ids = %v, want [batch-a] — internal/app needs this to also disable the old card", superseded)
	}
	if _, err := s.Resolve(first.ID, "tg:1", true); err != ErrSuperseded {
		t.Fatalf("resolving the superseded card: err = %v, want ErrSuperseded", err)
	}
	settled, err := s.Resolve(second.ID, "tg:1", true)
	if err != nil || settled.Decision != DecisionApproved {
		t.Fatalf("resolving the new card: settled=%+v err=%v", settled, err)
	}
}

// TestCreateSupersedingUnboundActionReportsNoBatch covers superseding an
// action whose card was never shown (Propose failed between Create and
// BindBatch) — there's no card to disable, so no batch id is reported.
func TestCreateSupersedingUnboundActionReportsNoBatch(t *testing.T) {
	s := openTest(t)
	s.Create("tg:1", "contact_business", "", args(t, 1), "A")
	_, superseded, err := s.Create("tg:1", "contact_business", "", args(t, 1), "B")
	if err != nil {
		t.Fatal(err)
	}
	if len(superseded) != 0 {
		t.Fatalf("superseded = %v, want none (the old action was never bound to a card)", superseded)
	}
}

// A different owner, or a different kind for the same owner, must not be
// superseded by an unrelated Create.
func TestCreateDoesNotSupersedeOtherOwnerOrKind(t *testing.T) {
	s := openTest(t)
	other, _, _ := s.Create("tg:2", "contact_business", "", args(t, 1), "X")
	diffKind, _, _ := s.Create("tg:1", "hold_for_me", "", args(t, 1), "Y")
	_, _, _ = s.Create("tg:1", "contact_business", "", args(t, 1), "Z")
	if a, _ := s.Get(other.ID); a.Decision != "" {
		t.Fatal("other owner's action was superseded")
	}
	if a, _ := s.Get(diffKind.ID); a.Decision != "" {
		t.Fatal("other kind's action was superseded")
	}
}

func TestBindAndFindByBatch(t *testing.T) {
	s := openTest(t)
	a, _, _ := s.Create("tg:1", "contact_business", "", args(t, 1), "X")
	if err := s.BindBatch(a.ID, "batch1"); err != nil {
		t.Fatal(err)
	}
	found, ok := s.FindByBatch("batch1")
	if !ok || found.ID != a.ID {
		t.Fatalf("FindByBatch: found=%+v ok=%v", found, ok)
	}
	if _, ok := s.FindByBatch("missing"); ok {
		t.Fatal("found a batch that was never bound")
	}
}

func TestBindBatchNotFound(t *testing.T) {
	s := openTest(t)
	if err := s.BindBatch("missing", "b1"); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestOpenPersistsAcrossReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir())
	s1, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s1.Create("tg:1", "contact_business", "task1", args(t, map[string]string{"business": "A"}), "X")
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.BindBatch(a.ID, "b1"); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s2.Get(a.ID)
	if !ok || got.TaskID != "task1" || got.BatchID != "b1" || got.Summary != "X" {
		t.Fatalf("reopened action = %+v ok=%v", got, ok)
	}
}

func TestCreateValidation(t *testing.T) {
	s := openTest(t)
	for _, c := range []struct{ owner, kind, summary string }{
		{"", "k", "s"}, {"o", "", "s"}, {"o", "k", ""},
	} {
		if _, _, err := s.Create(c.owner, c.kind, "", args(t, 1), c.summary); err == nil {
			t.Fatalf("expected error for %+v", c)
		}
	}
}
