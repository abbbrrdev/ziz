package store

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestReserveCallTodayConcurrentAndPersistent(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	st, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	const limit = 5
	var wg sync.WaitGroup
	results := make(chan bool, 40)
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := st.ReserveCallToday("u", "2026-11-28", limit)
			results <- ok
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for ok := range results {
		if ok {
			count++
		}
	}
	if count != limit {
		t.Fatalf("got %d reservations, want %d", count, limit)
	}
	st, err = Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		handle, day string
		limit       int
		want        bool
	}{
		{"u", "2026-11-28", limit, false}, {"u", "2026-11-29", 1, true}, {"u", "2026-11-28", limit, false}, {"u", "2026-11-28", limit + 1, true}, {"other", "2026-11-28", 0, false}, {"other", "2026-11-28", 1, true},
	} {
		ok, err := st.ReserveCallToday(tc.handle, tc.day, tc.limit)
		if err != nil || ok != tc.want {
			t.Fatalf("%+v: %v, %v", tc, ok, err)
		}
	}
}

func TestReserveCallTodaySaveFailure(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "state.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.ReserveCallToday("u", "2026-11-28", 1); err == nil || ok {
		t.Fatalf("save failure: %v, %v", ok, err)
	}
	if err := os.Remove(filepath.Join(dir, "state.json")); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.ReserveCallToday("u", "2026-11-28", 1); err != nil || !ok {
		t.Fatalf("retry: %v, %v", ok, err)
	}
}
