package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
)

type fakePlacesCount struct {
	n   int
	err error
}

func (f fakePlacesCount) Count() (int, time.Time, error) { return f.n, time.Time{}, f.err }
func TestPlacesCountHealthAndStartupWarning(t *testing.T) {
	for _, tc := range []struct {
		n    int
		err  error
		warn bool
	}{{3, nil, false}, {0, nil, true}, {0, errors.New("missing"), true}} {
		var log bytes.Buffer
		a := &app{cfg: &config.Config{DataDir: t.TempDir()}, log: slog.New(slog.NewTextHandler(&log, nil)), placesIndex: fakePlacesCount{tc.n, tc.err}}
		a.warnEmptyPlacesIndex()
		if (log.Len() > 0) != tc.warn {
			t.Fatalf("unexpected warning: %s", log.String())
		}
		b, err := json.Marshal(a.details(router{}))
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			PlacesCount int `json:"places_count"`
		}
		if err := json.Unmarshal(b, &result); err != nil || result.PlacesCount != tc.n {
			t.Fatalf("health: %s, %v", b, err)
		}
	}
}
