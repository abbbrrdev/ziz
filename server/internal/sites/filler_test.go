package sites

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

type countedSiteModel struct {
	mu       sync.Mutex
	response *claude.Response
	err      error
	calls    int
}

func (m *countedSiteModel) Create(context.Context, claude.Request) (*claude.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return m.response, m.err
}

func (m *countedSiteModel) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

type waitingSiteModel struct{}

func (waitingSiteModel) Create(ctx context.Context, _ claude.Request) (*claude.Response, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestFillerPrefersCloudOverLocal(t *testing.T) {
	cloud := &countedSiteModel{response: toolJSON(`{"kind":"event","title":"Облако"}`)}
	local := &countedSiteModel{response: toolJSON(`{"kind":"event","title":"Локально"}`)}
	svc := testService(t, NewFiller(cloud, local))
	result, err := svc.Create(context.Background(), "tg:1", "event", "событие")
	if err != nil {
		t.Fatal(err)
	}
	if result.Site.Content.Title != "Облако" || cloud.Calls() != 1 || local.Calls() != 0 {
		t.Fatalf("title=%q cloud=%d local=%d", result.Site.Content.Title, cloud.Calls(), local.Calls())
	}
}

func TestFillerUsesLocalOnlyWhenCloudUnavailable(t *testing.T) {
	cloud := &countedSiteModel{err: errors.New("cloud unavailable")}
	local := &countedSiteModel{response: toolJSON(`{"kind":"event","title":"Локально"}`)}
	svc := testService(t, NewFiller(cloud, local))
	result, err := svc.Create(context.Background(), "tg:1", "event", "событие")
	if err != nil {
		t.Fatal(err)
	}
	if result.Site.Content.Title != "Локально" || cloud.Calls() != 1 || local.Calls() != 1 {
		t.Fatalf("title=%q cloud=%d local=%d", result.Site.Content.Title, cloud.Calls(), local.Calls())
	}
}

func TestFillerDoesNotUseLocalAfterCloudInvalidJSON(t *testing.T) {
	cloud := &countedSiteModel{response: toolJSON(`{`)}
	local := &countedSiteModel{response: toolJSON(`{"kind":"event","title":"Не вызывать"}`)}
	svc := testService(t, NewFiller(cloud, local))
	result, err := svc.Create(context.Background(), "tg:1", "event", "событие")
	if err != nil {
		t.Fatal(err)
	}
	if result.Site.Content.Title == "Не вызывать" || local.Calls() != 0 {
		t.Fatalf("local must not run after cloud JSON failure: %#v, calls=%d", result.Site.Content, local.Calls())
	}
}

func TestFillerTimesOutAndExplainsToOwner(t *testing.T) {
	filler := NewFiller(waitingSiteModel{}, nil)
	filler.timeout = 10 * time.Millisecond
	svc := testService(t, filler)
	var statuses []string
	svc.SetProgressNotify(func(_ context.Context, _ string, text string) { statuses = append(statuses, text) })
	_, err := svc.Create(context.Background(), "tg:1", "event", "событие")
	if !errors.Is(err, ErrFillTimeout) {
		t.Fatalf("err = %v", err)
	}
	if len(statuses) != 2 || statuses[0] != "Собираю сайт…" || statuses[1] == "" {
		t.Fatalf("statuses = %#v", statuses)
	}
}
