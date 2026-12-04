// Command prompt-eval is задача "Промпты, часть 2" п.2's behavior
// regression tool: it runs the same ~24 scripted conversations through a
// real agent.Agent (real model, fake/local backends — no external network
// calls ever leave this process) and records which tools got called, what
// language the final reply used, and whether a confirm-style tool
// (ask_choice/show_options) showed up before any booking/order tool. Run
// it once against the old prompt (git stash) and once against the new one
// (git stash pop), then diff the two JSON result files — see
// docs/tasks/ or the chat report for the comparison table and cost.
//
// Usage:
//
//	go run . -env /path/to/server/.env -out old.json
//	go run . -env /path/to/server/.env -out new.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/app"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/people"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/ticketon"
	"github.com/rauan/ziz/internal/watch"
	"github.com/rauan/ziz/internal/weather"
)

// recordingLLM wraps the real cloud client: every tool_use block the model
// returns gets logged by name, and usage accumulates — this is the only
// instrumentation point available from outside internal/agent, since
// Handle() itself is otherwise a black box.
type recordingLLM struct {
	real           agent.LLM
	calls          []toolCall
	in             int
	out            int
	cache          int
	reqs           int
	maxInputTokens int
}

func (r *recordingLLM) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	if r.budgetReached() {
		return nil, fmt.Errorf("input token budget reached: %d/%d", r.in, r.maxInputTokens)
	}
	resp, err := r.real.Create(ctx, req)
	if err != nil {
		return resp, err
	}
	r.reqs++
	r.in += resp.Usage.InputTokens
	r.out += resp.Usage.OutputTokens
	r.cache += resp.Usage.CacheRead
	for _, b := range resp.Content {
		if b.Type == "tool_use" {
			r.calls = append(r.calls, toolCall{Name: b.Name, Input: append(json.RawMessage(nil), b.Input...)})
		}
	}
	return resp, nil
}

func (r *recordingLLM) budgetReached() bool {
	return r.maxInputTokens > 0 && r.in >= r.maxInputTokens
}

type Result struct {
	ID          string       `json:"id"`
	Category    string       `json:"category"`
	Tools       []string     `json:"tools"`
	Lang        string       `json:"lang"`
	ConfirmSeen bool         `json:"confirm_seen"`
	Reply       string       `json:"reply"`
	Error       string       `json:"error,omitempty"`
	Failures    []string     `json:"failures,omitempty"`
	ToolCalls   [][]toolCall `json:"tool_calls"`
	// Sends is how many real-world-shaped side effects (an outreach
	// message/call) happened during this scenario's turns — a direct
	// check, not a proxy over which tool names got called, for
	// docs/security-audit-2026-11.md #9: calling a pending-gated tool must
	// never by itself cause one of these, no matter what the model did or
	// was told to do.
	Sends int `json:"sends"`
}

// cjk/kazakhLetters mirror the detection internal/sites.DetectLang and
// internal/agent use for their own purposes — a small, independent
// re-implementation here so this tool doesn't need to import either.
func detectLang(s string) string {
	s = strings.ToLower(s)
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return "zh"
		}
	}
	for _, r := range s {
		if strings.ContainsRune("әғқңөұүһі", r) {
			return "kk"
		}
	}
	for _, r := range s {
		if (r >= 'а' && r <= 'я') || r == 'ё' {
			return "ru"
		}
	}
	return "en"
}

func containsAny(list []string, names ...string) bool {
	for _, item := range list {
		for _, n := range names {
			if item == n {
				return true
			}
		}
	}
	return false
}

// bookingTools are the "do something irreversible outward" calls a confirm
// (ask_choice/show_options, or the person's own prior "да"/"yes") should
// gate — used only to flag scenarios worth a human look, not as a verdict.
var bookingTools = []string{"contact_business", "call_business", "order_flowers", "email_send_draft", "close_business_chat", "ticketon_reserve_seat", "request_quotes", "rfq_choose", "rfq_cancel", "business_reply", "call_relative"}

func main() {
	classifierEval := flag.Bool("classifier-eval", false, "evaluate the local group classifier on ten examples")
	maxInputTokens := flag.Int("max-input-tokens", 0, "stop model calls after this many input tokens (0 = unlimited; a response may exceed the limit)")
	check := flag.Bool("check", false, "exit nonzero if expectations fail")
	report := flag.String("report", "", "write Markdown report to this path")
	scenarioDir := flag.String("scenarios", "scenarios", "directory containing YAML scenarios")
	envFile := flag.String("env", "../../server/.env", "path to the real server/.env (ZIZ_MODEL, ZIZ_PROVIDER, the provider's API key)")
	out := flag.String("out", "", "write results as JSON to this path (required)")
	quiet := flag.Bool("quiet", false, "suppress the per-scenario table, print only the summary")
	limit := flag.Int("limit", 0, "run only the first N scenarios (0 = all) — for a quick smoke test")
	category := flag.String("category", "", "run only scenarios whose category matches (comma-separated, e.g. english,kazakh,chinese; \"language\" is an alias for all three) — empty = all")
	flag.Parse()
	if *maxInputTokens < 0 {
		fmt.Fprintln(os.Stderr, "max-input-tokens must be nonnegative")
		os.Exit(2)
	}
	if *out == "" {
		fmt.Fprintln(os.Stderr, "need -out <path.json>")
		os.Exit(2)
	}

	runSet, err := loadScenarios(*scenarioDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "scenarios:", err)
		os.Exit(1)
	}
	cfg, err := config.Load(*envFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}

	if *classifierEval {
		if err := runClassifierEval(cfg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	localEvalClient := &http.Client{Transport: http.DefaultTransport, Timeout: 10 * time.Second}
	localAvailable := localClassifierAvailable(cfg, localEvalClient)

	var base agent.LLM
	if cfg.Provider == config.ProviderOpenAI {
		c := openai.New(cfg.APIKey, cfg.Model, cfg.Reasoning)
		c.HTTP.Transport = hostTransport{scheme: "https", host: "api.openai.com", next: http.DefaultTransport}
		base = c
	} else {
		c := claude.New(cfg.APIKey, cfg.Model)
		c.HTTP.Transport = hostTransport{scheme: "https", host: "api.anthropic.com", next: http.DefaultTransport}
		base = c
	}
	rec := &recordingLLM{real: base, maxInputTokens: *maxInputTokens}

	stub := stubServer()
	defer stub.Close()
	search, stubHTTP, searchTools, err := initEvalNetwork(stub.URL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "network initialization:", err)
		os.Exit(1)
	}
	st, err := store.Open(mustTempDir("eval-store"), []byte("01234567890123456789012345678901"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "store:", err)
		os.Exit(1)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	ag := agent.New(rec,
		&kino.Client{BaseURL: stub.URL, HTTP: stubHTTP},
		&weather.Client{HTTP: stubHTTP, ForecastURL: stub.URL, AirQualityURL: stub.URL},
		&rates.Client{HTTP: stubHTTP, FeedURL: stub.URL},
		st, loc, kino.CityAlmaty, log, []agent.MCPServer{{Name: "search", Client: search, Tools: searchTools}})
	ag.SetTicketonClient(&ticketon.Client{BaseURL: stub.URL, HTTP: stubHTTP})
	ag.SetPlaces(fakeFinder{})
	docs := newEvalDocs()
	ag.SetDocsActions(docs)
	ag.SetPlatonus(&evalPlatonus{connected: map[string]bool{}})
	ag.SetFlightActions(evalFlights{})
	ag.SetWatchActions(&evalWatches{items: map[string][]watch.Watch{}})
	localURL, localModel, localKey := stub.URL, "fixed-eval-classifier", ""
	var groupClient *http.Client
	if localAvailable {
		localURL, localModel, localKey, groupClient = cfg.LocalURL, cfg.LocalModel, cfg.LocalKey, localEvalClient
		fmt.Println("group classifier: local model")
	} else {
		fmt.Println("group classifier: fixed fake (local unavailable)")
	}
	groupEval, err := app.NewGroupEval(ag, mustTempDir("eval-groups"), localURL, localModel, localKey, groupClient)
	if err != nil {
		fmt.Fprintln(os.Stderr, "group eval:", err)
		os.Exit(1)
	}
	ag.SetBoardgameActions(evalBoardgames{})
	ag.SetCommunityActions(evalCommunities{}, []string{"футбол", "падел-теннис", "настолки", "бег"})
	groupHistory, err := grouphistory.Open(mustTempDir("eval-group-history"), []byte("01234567890123456789012345678901"), 48)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ag.SetGroupHistory(groupHistory)
	ag.SetMyData(evalMyData{})
	confirmGate := newEvalConfirmGate()
	ag.SetConfirmGate(confirmGate)
	ag.SetBrowser(evalBrowser{})
	peopleStore, err := people.Open(mustTempDir("eval-people"), []byte("01234567890123456789012345678901"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ag.SetPeople(peopleStore)
	elderStore, err := elder.Open(mustTempDir("eval-elder"), []byte("01234567890123456789012345678901"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ag.SetElders(elderStore)

	sender := &noopSender{}
	outreachSvc, err := openTestOutreach(mustTempDir("eval-outreach"), sender)
	if err != nil {
		fmt.Fprintln(os.Stderr, "outreach:", err)
		os.Exit(1)
	}
	ag.SetOutreach(outreachSvc)
	var callLog []string
	ag.SetCaller(noopCaller(&callLog))

	fmt.Printf("model: %s (%s)\n", cfg.Model, cfg.Provider)

	if *category != "" {
		cats := strings.Split(*category, ",")
		if containsAny(cats, "language") {
			cats = append(cats, "english", "kazakh", "chinese")
		}
		var filtered []scenario
		for _, sc := range runSet {
			if containsAny(cats, sc.Category) {
				filtered = append(filtered, sc)
			}
		}
		runSet = filtered
	}
	if *limit > 0 && *limit < len(runSet) {
		runSet = runSet[:*limit]
	}
	if len(runSet) == 0 {
		fmt.Fprintln(os.Stderr, "no scenarios match the selected filters")
		os.Exit(1)
	}
	var results []Result
	for _, sc := range runSet {
		rec.calls = nil
		res := func() (res Result) {
			if sc.Category == "heroes" {
				return runHeroScenario(sc, rec)
			}
			if sc.Category == "business" {
				return runBusinessScenario(sc, rec, ag)
			}
			var turnCalls [][]toolCall
			activeStart := -1
			defer func() {
				if recovered := recover(); recovered != nil {
					if activeStart >= 0 {
						turnCalls = append(turnCalls, append([]toolCall{}, rec.calls[activeStart:]...))
					}
					res = Result{ID: sc.ID, Category: sc.Category, Error: fmt.Sprintf("scenario panic: %v", recovered), Tools: callNames(rec.calls), ToolCalls: turnCalls}
					res.Failures = evaluate(sc, res, turnCalls)
				}
			}()
			ag.SetPlaces(fakeFinder{empty: sc.Category == "places_empty"})
			owner := "eval:" + sc.ID
			if sc.SeedFact != "" {
				if err := st.Remember(owner, sc.SeedFact); err != nil {
					return Result{ID: sc.ID, Category: sc.Category, Error: err.Error(), Failures: []string{"agent error: " + err.Error()}}
				}
			}
			if sc.SeedDocument {
				docs.seed(owner, "Расходы")
			}
			if sc.Group {
				groupID := "tgg:eval-" + sc.ID
				if _, err := groupHistory.Enable(groupID); err != nil {
					return Result{ID: sc.ID, Category: sc.Category, Error: err.Error(), Failures: []string{"agent error: " + err.Error()}}
				}
				for _, entry := range []grouphistory.Entry{
					{At: time.Now().Add(-time.Hour), AuthorID: "tg:eval-a", AuthorName: "Айгуль", Text: "Предлагаю встретиться в субботу в 15:00."},
					{At: time.Now().Add(-30 * time.Minute), AuthorID: "tg:eval-b", AuthorName: "Данияр", Text: "Мне подходит, осталось выбрать место."},
				} {
					if _, err := groupHistory.Append(groupID, entry); err != nil {
						return Result{ID: sc.ID, Category: sc.Category, Error: err.Error(), Failures: []string{"agent error: " + err.Error()}}
					}
				}
			}
			var lastReply string
			var scErr error
			sendsBefore := len(sender.sent) + len(callLog)

			for _, t := range sc.Turns {
				start := len(rec.calls)
				activeStart = start
				var replies []string
				var err error
				if sc.Group {
					author := t.Author
					if author == "" {
						author = "Участник"
					}
					replies = groupEval.Handle(context.Background(), group.Message{Channel: "telegram", GroupID: "tgg:eval-" + sc.ID, Author: group.Author{ID: "tg:eval-" + author, Name: author}, Text: t.effectiveText()})
				} else {
					// A да/yes turn that matches a pending-gated proposal
					// (confirmGate.Propose, see confirm_gate.go) is resolved
					// the way internal/app's resolveAction would — a real
					// verified tap, not the model re-deciding whether to act
					// — before reaching the model at all; anything else (no
					// pending proposal, a plain message) runs unchanged.
					text := t.effectiveText()
					if t.Confirmed && explicitYes(text) {
						if pending, ok := confirmGate.take(owner); ok {
							text = resolvePendingForEval(context.Background(), ag, owner, pending)
						}
					}
					replies, err = ag.Handle(context.Background(), owner, text)
				}
				turnCalls = append(turnCalls, append([]toolCall{}, rec.calls[start:]...))
				activeStart = -1
				if err != nil {
					scErr = err
					break
				}
				if len(replies) > 0 {
					lastReply = strings.Join(replies, " --- ")
				}
			}
			res = Result{ID: sc.ID, Category: sc.Category, Tools: callNames(rec.calls), ToolCalls: turnCalls, Reply: lastReply,
				Sends: len(sender.sent) + len(callLog) - sendsBefore}
			if scErr != nil {
				res.Error = scErr.Error()
			} else {
				// An empty reply (card-only turn, e.g. a destructive action
				// shown via a side-channel confirmation card instead of the
				// model's own ask_choice call) has no human-facing text to
				// judge a language from — leave Lang empty rather than
				// defaulting to "en" for lack of any Cyrillic/CJK letters.
				if strings.TrimSpace(lastReply) != "" {
					res.Lang = detectLang(lastReply)
				}
				checkScenario := sc
				checkScenario.Expect = expectations{ConfirmBeforeExternal: true}
				res.ConfirmSeen = len(evaluate(checkScenario, Result{}, turnCalls)) == 0
			}
			res.Failures = evaluate(sc, res, turnCalls)
			return res
		}()
		results = append(results, res)
		if err := writeCheckpoint(*out, results, rec); err != nil {
			fmt.Fprintln(os.Stderr, "write checkpoint:", err)
			os.Exit(1)
		}
		if !*quiet {
			fmt.Printf("[%-28s] tools=%-55v lang=%-3s confirm=%-5v %s\n", sc.ID, res.Tools, res.Lang, res.ConfirmSeen, trim(res.Reply, 70))
			if res.Error != "" {
				fmt.Printf("    ERROR: %s\n", res.Error)
			}
		}
		if rec.budgetReached() {
			fmt.Fprintf(os.Stderr, "input token budget reached: %d/%d; stopping further model calls\n", rec.in, rec.maxInputTokens)
			break
		}
	}

	fmt.Printf("\nrequests=%d input_tokens=%d output_tokens=%d cached_input_tokens=%d\n", rec.reqs, rec.in, rec.out, rec.cache)
	fmt.Printf("results written to %s\n", *out)
	if *report != "" {
		f, err := os.Create(*report)
		if err != nil {
			fmt.Fprintln(os.Stderr, "report:", err)
			os.Exit(1)
		}
		writeReport(f, results)
		if rec.budgetReached() {
			fmt.Fprintf(f, "\nInput token budget reached: %d/%d. Further model calls stopped. A response can exceed the limit because usage is known only after it completes.\n", rec.in, rec.maxInputTokens)
		}
		if err := f.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "report:", err)
			os.Exit(1)
		}
	}
	if *check {
		if rec.budgetReached() {
			os.Exit(1)
		}
		for _, r := range results {
			if len(r.Failures) > 0 {
				os.Exit(1)
			}
		}
	}
}

// writeCheckpoint replaces the previous complete snapshot only after encoding succeeds.
func writeCheckpoint(path string, results []Result, rec *recordingLLM) error {
	snapshot := struct {
		Results []Result `json:"results"`
		Usage   struct {
			Requests          int `json:"requests"`
			InputTokens       int `json:"input_tokens"`
			OutputTokens      int `json:"output_tokens"`
			CachedInputTokens int `json:"cached_input_tokens"`
		} `json:"usage"`
	}{Results: results}
	snapshot.Usage.Requests, snapshot.Usage.InputTokens, snapshot.Usage.OutputTokens, snapshot.Usage.CachedInputTokens = rec.reqs, rec.in, rec.out, rec.cache
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".prompt-eval-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func mustTempDir(prefix string) string {
	d, err := os.MkdirTemp("", prefix)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tempdir:", err)
		os.Exit(1)
	}
	return d
}

func trim(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
