package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/places"
)

// eightPoints is the live case: 8 branches, phones and hours, addresses
// only from the offline geocoder (some only a district).
type eightPoints struct{}

func (eightPoints) Source() string { return "OpenStreetMap" }
func (eightPoints) Search(context.Context, string, float64, float64, int, int, time.Time) ([]places.Place, error) {
	districts := []string{"район Есиль", "район Сарыарка", "район Есиль", "район Алматы", "район Сарыарка", "район Есиль", "район Байконур", "район Алматы"}
	var out []places.Place
	for i, d := range districts {
		p := places.Place{ID: fmt.Sprint(i), Name: "Тәп-Тәтті", District: d, Phones: []string{fmt.Sprintf("+7705111220%d", i)},
			Hours: "08:00-21:00", Lat: 51.10 + float64(i)*0.01, Lon: 71.40}
		if i == 0 {
			p.Address, p.Landmark = "пр. Мангилик Ел 55", "ТРЦ Хан Шатыр"
		}
		out = append(out, p)
	}
	return out, nil
}

func TestBranchListShortPagedAndNearestAfterLocation(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.a.agent.SetPlaces(eightPoints{})
	e.llm.resps = []*claude.Response{orderToolCall(cakeArgs), endTurn("Выберите, пожалуйста, филиал — список уже выше.")}
	replies, err := e.a.agent.Handle(e.d.ctx, ofAuthor, "закажи Трилече в Тәп-Тәтті на завтра 18:00")
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 0 {
		t.Fatalf("the list is the whole answer, got extra %q", replies)
	}
	if len(e.wa.polls) != 1 {
		t.Fatalf("polls %v", e.wa.polls)
	}
	poll := e.wa.polls[0]
	for _, s := range []string{"У Тәп-Тәтті в Астане 8 точек — с какой забираете?", "пр. Мангилик Ел 55", "Ещё 3"} {
		if !strings.Contains(poll, s) {
			t.Fatalf("poll lacks %q: %s", s, poll)
		}
	}
	if n := strings.Count(poll, ",") + 1; n > 6 {
		t.Fatalf("at most 5 branches + «Ещё»: %d options in %s", n, poll)
	}
	hist := e.a.store.User(ofAuthor, 0).History
	if last := hist[len(hist)-1].Text; strings.Contains(last, "уже выше") || !strings.Contains(last, "ТРЦ Хан Шатыр · 08:00-21:00 · +77051112200") {
		t.Fatalf("history: %s", last)
	}

	e.a.incoming(e.d, e.r, ofAuthor, "ещё")
	if len(e.wa.polls) != 2 || !strings.Contains(e.wa.polls[1], "район Алматы") || strings.Contains(e.wa.polls[1], "Мангилик") {
		t.Fatalf("second page: %v", e.wa.polls)
	}

	e.a.incomingLocation(e.d, e.r, ofAuthor, 51.171, 71.40) // next to the 8th branch
	if len(e.wa.polls) != 3 {
		t.Fatalf("no list after location: %v", e.wa.polls)
	}
	o, _ := e.a.orderFlow.store.Choosing(ofAuthor, ofAuthor)
	if l := branchList(o); l.Shown[0] != 7 || !strings.Contains(l.Text(), "1) район Алматы · 08:00-21:00 · +77051112207 · 100 м от вас") {
		t.Fatalf("nearest first: %v\n%s", l.Shown, l.Text())
	}
	if strings.Contains(e.wa.polls[2], "Пришлите локацию") {
		t.Fatalf("location already shared: %s", e.wa.polls[2])
	}
}
