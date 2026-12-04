package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/places"
)

type failingPlacesFinder struct{ err error }

func (f failingPlacesFinder) Source() string { return "test" }
func (f failingPlacesFinder) Search(context.Context, string, float64, float64, int, int, time.Time) ([]places.Place, error) {
	return nil, f.err
}
func TestFindPlacesFailureSuggestsWebSearch(t *testing.T) {
	cause := errors.New("index unavailable")
	a := &Agent{places: failingPlacesFinder{cause}}
	_, err := runFindPlaces(context.Background(), a, toolCtx{city: kino.CityAlmaty}, json.RawMessage(`{"query":"торт"}`))
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "search__web_search") {
		t.Fatalf("error = %v", err)
	}
}
