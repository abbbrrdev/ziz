package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/watch"
)

// isolateHTTP guards requests using the default transport, including redirects.
// Model clients must capture their own transport before this is installed.
func isolateHTTP(stubURL string) error {
	u, err := url.Parse(stubURL)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return fmt.Errorf("invalid stub URL")
	}
	http.DefaultTransport = stubOnlyTransport{host: u.Host, next: http.DefaultTransport}
	return nil
}

type stubOnlyTransport struct {
	host string
	next http.RoundTripper
}

func (t stubOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "http" || r.URL.Host != t.host || r.Host != "" && r.Host != t.host {
		return nil, fmt.Errorf("prompt-eval: blocked network request")
	}
	return t.next.RoundTrip(r)
}

type evalDocs struct {
	docs  map[string]agent.DocResult
	specs map[string]docgen.Spec
}

func newEvalDocs() *evalDocs {
	return &evalDocs{map[string]agent.DocResult{}, map[string]docgen.Spec{}}
}
func (d *evalDocs) Create(_ context.Context, owner, title string, s docgen.Spec) (agent.DocResult, error) {
	id := fmt.Sprintf("doc%d", len(d.docs)+1)
	v := agent.DocResult{ID: id, Kind: string(s.Kind), Title: title, Filename: title + "." + string(s.Kind), URL: "https://example.invalid/d/" + id, Summary: "Тестовый документ"}
	d.docs[owner+"/"+id] = v
	d.specs[owner+"/"+id] = s
	return v, nil
}

// seed pre-creates a plausible xlsx table for owner, bypassing the model —
// for scenarios whose premise ("add a column to my last table") only makes
// sense once a previous document already exists.
func (d *evalDocs) seed(owner, title string) agent.DocResult {
	v, _ := d.Create(context.Background(), owner, title, docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{
		Name:    "Лист1",
		Columns: []docgen.Column{{Name: "Дата", Type: docgen.ColDate}, {Name: "Сумма", Type: docgen.ColMoneyKZT}},
		Rows:    [][]any{{"2026-11-01", 5000}},
	}}}})
	return v
}

func (d *evalDocs) Update(_ context.Context, owner, id, title string, s docgen.Spec) (agent.DocResult, error) {
	v, _, e := d.Get(owner, id)
	if e != nil {
		return v, e
	}
	v.Title = title
	d.docs[owner+"/"+id] = v
	d.specs[owner+"/"+id] = s
	return v, nil
}
func (d *evalDocs) UpdatePatch(_ context.Context, owner, id, title string, _ []docgen.XlsxPatchOp) (agent.DocResult, error) {
	v, _, e := d.Get(owner, id)
	return v, e
}
func (d *evalDocs) Generate(ctx context.Context, owner string, r agent.GenerateRequest) (agent.DocResult, error) {
	return d.Create(ctx, owner, "Тестовый документ", docgen.Spec{Kind: docgen.Kind(r.Kind)})
}
func (d *evalDocs) Find(owner, id, sheet, query, column string) (agent.DocFindResult, error) {
	_, _, e := d.Get(owner, id)
	return agent.DocFindResult{}, e
}
func (d *evalDocs) Get(owner, id string) (agent.DocResult, docgen.Spec, error) {
	v, ok := d.docs[owner+"/"+id]
	if !ok {
		return v, docgen.Spec{}, fmt.Errorf("документ не найден")
	}
	return v, d.specs[owner+"/"+id], nil
}
func (d *evalDocs) List(owner string) []agent.DocResult {
	var out []agent.DocResult
	for k, v := range d.docs {
		if strings.HasPrefix(k, owner+"/") {
			out = append(out, v)
		}
	}
	return out
}
func (d *evalDocs) Delete(owner, id string) error {
	delete(d.docs, owner+"/"+id)
	delete(d.specs, owner+"/"+id)
	return nil
}
func (*evalDocs) PendingPhotos(string) []docstore.PendingPhoto { return nil }

type evalPlatonus struct{ connected map[string]bool }

func (p *evalPlatonus) Connect(_ context.Context, owner, _, _, _ string) (string, error) {
	p.connected[owner] = true
	return "Тестовый Platonus подключён", nil
}
func (p *evalPlatonus) Status(owner string) (string, bool) {
	return "Тестовый Platonus подключён", p.connected[owner]
}
func (p *evalPlatonus) Disconnect(owner string) (bool, error) {
	v := p.connected[owner]
	delete(p.connected, owner)
	return v, nil
}

type evalFlights struct{}

func (evalFlights) Search(_ context.Context, _ string, r agent.FlightSearchRequest) (string, error) {
	if r.Watch {
		return fmt.Sprintf("Тестовый результат: %s — %s, от 45 000 ₸. Буду следить за ценой и сообщу, если упадёт.", r.Origin, r.Destination), nil
	}
	return fmt.Sprintf("Тестовый результат: %s — %s, от 45 000 ₸. Бронирование не выполнено.", r.Origin, r.Destination), nil
}

type evalWatches struct{ items map[string][]watch.Watch }

func (w *evalWatches) Create(_ context.Context, owner, query, url string, min, max float64) (watch.Watch, error) {
	v := watch.Watch{ID: fmt.Sprintf("watch%d", len(w.items[owner])+1), Owner: owner, Query: query, URL: url, PriceMin: min, PriceMax: max}
	w.items[owner] = append(w.items[owner], v)
	return v, nil
}
func (w *evalWatches) CreateNBKRate(ctx context.Context, owner, query, currency string, threshold float64, direction string) (watch.Watch, error) {
	v, e := w.Create(ctx, owner, query, "", 0, 0)
	v.Currency = currency
	v.Threshold = threshold
	v.ThresholdDirection = direction
	w.items[owner][len(w.items[owner])-1] = v
	return v, e
}
func (w *evalWatches) List(owner string) []watch.Watch {
	return append([]watch.Watch(nil), w.items[owner]...)
}
func (w *evalWatches) Cancel(owner, fragment string) ([]string, error) {
	var matches []string
	for _, v := range w.items[owner] {
		if strings.Contains(strings.ToLower(v.Query), strings.ToLower(fragment)) {
			matches = append(matches, v.Query)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] no active watch with that description found")
	}
	if len(matches) == 1 {
		var keep []watch.Watch
		for _, v := range w.items[owner] {
			if v.Query != matches[0] {
				keep = append(keep, v)
			}
		}
		w.items[owner] = keep
	}
	return matches, nil
}

type evalGroups struct{}

func (evalGroups) CreatePoll(context.Context, group.Message, string, []string, bool) (group.Poll, error) {
	return group.Poll{}, nil
}
func (evalGroups) ClosePoll(context.Context, group.Message, string) (group.Result, error) {
	return group.Result{}, nil
}
func (evalGroups) LinkBrowser(group.Message, string) {}
func (evalGroups) DirectMessage(context.Context, group.Message, group.Author, string) error {
	return nil
}

type evalBoardgames struct{}

// Create echoes the given options back with generated ids and a plausible
// link, instead of a bare zero value: an empty-looking "success" (no
// meetup_id, no options) reads to the model as a failure, and it apologizes
// to the person instead of inviting them to the link — this fake exists to
// judge the prompt's behavior, not to leave it guessing.
func (evalBoardgames) Create(_ context.Context, _ string, _ *group.Message, _ string, options []boardgames.Option, _ bool) (agent.BoardgameCreated, error) {
	out := make([]boardgames.Option, len(options))
	for i, o := range options {
		o.ID = fmt.Sprintf("o%d", i+1)
		out[i] = o
	}
	return agent.BoardgameCreated{Meetup: boardgames.Meetup{ID: "test-meetup-1", Options: out}, URL: "https://ziz.example.test/i/test1234"}, nil
}
func (evalBoardgames) Summary(context.Context, string, string) (boardgames.Summary, error) {
	return boardgames.Summary{}, nil
}
func (evalBoardgames) Choose(context.Context, string, *group.Message, string, string) (boardgames.Meetup, error) {
	return boardgames.Meetup{}, nil
}

type evalCommunities struct{}

// Create/Find echo a plausible registered community back with a real-shaped
// invite link, same reasoning as evalBoardgames above: an empty result reads
// as failure to the model and it apologizes instead of inviting the person.
func (evalCommunities) Create(_ context.Context, _ string, _ *group.Message, topic, city, title, description, rules string, public bool) (communities.Community, error) {
	return communities.Community{ID: "comm1", Topic: topic, City: city, Title: title, Description: description, Rules: rules, Public: public, InviteLink: "https://t.me/+testlink123"}, nil
}
// Find returns exactly one match: this harness never wires
// agent.SetRichActions (ask_choice/show_options aren't offered to the model
// here at all — see docs/architecture/prompt-eval.md's limitations), so a
// 2+-result card (internal/agent/communities.go's a.rich.ShowOptions call)
// would panic on a nil a.rich. The single-result path (link spoken as plain
// text) is the one this harness can actually exercise end to end; the card
// path has its own unit test (TestCommunityFindMultipleResultsShowCard...).
func (evalCommunities) Find(_ context.Context, topic, city string) []communities.Community {
	return []communities.Community{
		{ID: "comm1", Topic: topic, City: city, Title: "Тестовое сообщество", Rules: "18+, уважайте друг друга", InviteLink: "https://t.me/+testlink123"},
	}
}
func (evalCommunities) ByGroup(context.Context, string) (communities.Community, bool) {
	return communities.Community{ID: "comm1", Title: "Тестовое сообщество"}, true
}
func (evalCommunities) Report(context.Context, string, string, string) error { return nil }

type evalMyData struct{}

func (evalMyData) Summary(context.Context, string) (string, error) {
	return "Тестовые данные: история и настройки.", nil
}
func (evalMyData) Export(context.Context, string) error { return nil }
func (evalMyData) RequestDelete(context.Context, string) (string, error) {
	return "Подтвердите удаление тестовых данных.", nil
}
func (evalMyData) Delete(context.Context, string) (string, error) {
	return "Тестовые данные удалены.", nil
}
func (evalMyData) DeleteDocuments(context.Context, string) (int, error) { return 0, nil }
func (evalMyData) DeleteSites(context.Context, string) (int, error)     { return 0, nil }

type evalBrowser struct{}

func (evalBrowser) Start(context.Context, string, string, string, bool) (string, error) {
	return "eval-browser", nil
}
func (evalBrowser) StartAt(context.Context, string, string, string, string, bool) (string, error) {
	return "eval-browser", nil
}
func (evalBrowser) Stop(string) bool            { return true }
func (evalBrowser) Confirm(string, string) bool { return false }

// hostTransport also checks redirects because each HTTP request passes here.
type hostTransport struct {
	scheme, host string
	next         http.RoundTripper
}

func (t hostTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != t.scheme || r.URL.Host != t.host || r.Host != "" && r.Host != t.host {
		return nil, fmt.Errorf("prompt-eval: blocked network request")
	}
	return t.next.RoundTrip(r)
}

// initEvalNetwork constructs MCP before installing the default transport guard:
// mcp.New clones http.DefaultTransport and requires its concrete type.
func initEvalNetwork(stubURL string) (*mcp.Client, *http.Client, []mcp.Tool, error) {
	search := mcp.New("search", stubURL+"/mcp", "")
	if err := isolateHTTP(stubURL); err != nil {
		return nil, nil, nil, err
	}
	client := &http.Client{Transport: http.DefaultTransport}
	search.HTTP = client
	if err := search.Initialize(context.Background()); err != nil {
		return nil, nil, nil, err
	}
	list, err := search.ListTools(context.Background())
	return search, client, list, err
}
