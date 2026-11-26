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
	"os"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/ticketon"
	"github.com/rauan/ziz/internal/weather"
)

// recordingLLM wraps the real cloud client: every tool_use block the model
// returns gets logged by name, and usage accumulates — this is the only
// instrumentation point available from outside internal/agent, since
// Handle() itself is otherwise a black box.
type recordingLLM struct {
	real  agent.LLM
	calls []string
	in    int
	out   int
	cache int
	reqs  int
}

func (r *recordingLLM) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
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
			r.calls = append(r.calls, b.Name)
		}
	}
	return resp, nil
}

type Result struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Tools       []string `json:"tools"`
	Lang        string   `json:"lang"`
	ConfirmSeen bool     `json:"confirm_seen"`
	Reply       string   `json:"reply"`
	Error       string   `json:"error,omitempty"`
	Failures    []string `json:"failures,omitempty"`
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
	check := flag.Bool("check", false, "exit nonzero if expectations fail")
	report := flag.String("report", "", "write Markdown report to this path")
	scenarioDir := flag.String("scenarios", "scenarios", "directory containing YAML scenarios")
	envFile := flag.String("env", "../../server/.env", "path to the real server/.env (ZIZ_MODEL, ZIZ_PROVIDER, the provider's API key)")
	out := flag.String("out", "", "write results as JSON to this path (required)")
	quiet := flag.Bool("quiet", false, "suppress the per-scenario table, print only the summary")
	limit := flag.Int("limit", 0, "run only the first N scenarios (0 = all) — for a quick smoke test")
	category := flag.String("category", "", "run only scenarios whose category matches (comma-separated, e.g. english,kazakh,chinese; \"language\" is an alias for all three) — empty = all")
	flag.Parse()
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

	var base agent.LLM
	if cfg.Provider == config.ProviderOpenAI {
		base = openai.New(cfg.APIKey, cfg.Model, cfg.Reasoning)
	} else {
		base = claude.New(cfg.APIKey, cfg.Model)
	}
	rec := &recordingLLM{real: base}

	stub := stubServer()
	defer stub.Close()

	st, err := store.Open(mustTempDir("eval-store"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "store:", err)
		os.Exit(1)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	ag := agent.New(rec,
		&kino.Client{BaseURL: stub.URL, HTTP: stub.Client()},
		&weather.Client{HTTP: stub.Client(), ForecastURL: stub.URL, AirQualityURL: stub.URL},
		&rates.Client{HTTP: stub.Client(), FeedURL: stub.URL},
		st, loc, kino.CityAlmaty, log, nil)
	ag.SetTicketonClient(&ticketon.Client{BaseURL: stub.URL, HTTP: stub.Client()})
	ag.SetPlaces(fakeFinder{})

	outreachSvc, err := openTestOutreach(mustTempDir("eval-outreach"), &noopSender{})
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
		var lastReply string
		var scErr error
		var turnCalls [][]string
		for _, t := range sc.Turns {
			start := len(rec.calls)
			replies, err := ag.Handle(context.Background(), "eval:"+sc.ID, t.effectiveText())
			turnCalls = append(turnCalls, append([]string{}, rec.calls[start:]...))
			if err != nil {
				scErr = err
				break
			}
			if len(replies) > 0 {
				lastReply = strings.Join(replies, " --- ")
			}
		}
		res := Result{ID: sc.ID, Category: sc.Category, Tools: append([]string{}, rec.calls...), Reply: lastReply}
		if scErr != nil {
			res.Error = scErr.Error()
		} else {
			res.Lang = detectLang(lastReply)
			checkScenario := sc
			checkScenario.Expect = expectations{ConfirmBeforeExternal: true}
			res.ConfirmSeen = len(evaluate(checkScenario, Result{}, turnCalls)) == 0
		}
		res.Failures = evaluate(sc, res, turnCalls)
		results = append(results, res)
		if !*quiet {
			fmt.Printf("[%-28s] tools=%-55v lang=%-3s confirm=%-5v %s\n", sc.ID, res.Tools, res.Lang, res.ConfirmSeen, trim(res.Reply, 70))
			if res.Error != "" {
				fmt.Printf("    ERROR: %s\n", res.Error)
			}
		}
	}

	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "write:", err)
		os.Exit(1)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(results); err != nil {
		fmt.Fprintln(os.Stderr, "encode:", err)
		os.Exit(1)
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
		if err := f.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "report:", err)
			os.Exit(1)
		}
	}
	if *check {
		for _, r := range results {
			if len(r.Failures) > 0 {
				os.Exit(1)
			}
		}
	}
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
