package research

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/i18n"
)

// Deps is everything Run needs beyond the Request itself. HTTP overrides
// the page-fetch client (tests point it at an httptest server); nil uses a
// plain 15s-timeout client.
type Deps struct {
	Model  Model
	Search SearchFunc
	HTTP   *http.Client
}

// sourceRegistry dedupes sources by URL across every subquestion (they run
// concurrently and often find the same page) and hands out one stable
// citation number per URL, assigned the first time it's seen — so [N] means
// the same source everywhere in the final report, not per-subquestion.
type sourceRegistry struct {
	mu    sync.Mutex
	byURL map[string]*Source
	nextN int
}

func newSourceRegistry() *sourceRegistry { return &sourceRegistry{byURL: map[string]*Source{}} }

func (r *sourceRegistry) getOrCreate(url, title string) *Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.byURL[url]; ok {
		return s
	}
	r.nextN++
	s := &Source{N: r.nextN, Title: title, URL: url}
	r.byURL[url] = s
	return s
}

// subResults holds every subquestion's SubReport behind a mutex — Run's
// goroutines may still be writing to it after the overall ctx times out
// (they are abandoned, not killed, once their own ctx-aware calls return),
// so every read/write must go through set/snapshot, never a bare slice
// index, or a late write races with Run reading the "final" answers.
type subResults struct {
	mu      sync.Mutex
	reports []SubReport
	filled  []bool
}

func newSubResults(questions []string) *subResults {
	r := &subResults{reports: make([]SubReport, len(questions)), filled: make([]bool, len(questions))}
	for i, q := range questions {
		r.reports[i] = SubReport{Question: q}
	}
	return r
}

func (r *subResults) set(i int, sr SubReport) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reports[i] = sr
	r.filled[i] = true
}

// snapshot returns a copy of every report so far, plus whether every
// subquestion actually finished (vs. still carrying its placeholder).
func (r *subResults) snapshot(lang string) ([]SubReport, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SubReport, len(r.reports))
	copy(out, r.reports)
	allDone := true
	for i, filled := range r.filled {
		if !filled {
			allDone = false
			out[i].Answer = i18n.T(lang, "research.subquestion_timed_out")
		}
	}
	return out, allDone
}

// Run executes задача 34's whole pipeline: plan → (search + read + answer)
// per subquestion, bounded to MaxConcurrent at once and a shared search/page
// budget → final summary. A timed-out ctx still produces a report: whatever
// subquestions finished keep their answers, unfinished ones are marked, and
// the summary step always gets its own short deadline independent of ctx so
// a report comes back even when the caller's overall timeout already fired
// (задача 34: "таймаут — частичный отчёт с пометкой").
func Run(ctx context.Context, deps Deps, req Request) (Report, error) {
	httpClient := deps.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	pc := &pageClient{HTTP: httpClient}
	bud := newBudget(MaxSearches, req.maxPages())
	reg := newSourceRegistry()

	system, user := planPrompt(req)
	raw, err := askJSONRetry(ctx, deps.Model, system, user, "research_plan", planSchema(), validatePlan)
	if err != nil {
		return Report{}, err
	}
	var p plan
	_ = json.Unmarshal(raw, &p)

	questions := make([]string, len(p.Subquestions))
	for i, sq := range p.Subquestions {
		questions[i] = sq.Question
	}
	results := newSubResults(questions)
	var wg sync.WaitGroup
	sem := make(chan struct{}, MaxConcurrent)
	for i, sq := range p.Subquestions {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, question string, queries []string) {
			defer wg.Done()
			defer func() { <-sem }()
			sr := processSubquestion(ctx, deps, pc, bud, reg, req.Topic, question, queries, req.Lang)
			results.set(i, sr)
		}(i, sq.Question, sq.Queries)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}

	// snapshot is safe even if some goroutines above are still running
	// (abandoned after ctx.Done()): results is mutex-guarded, so a late
	// write from an orphaned goroutine race-free, just not read again here.
	subs, allDone := results.snapshot(req.Lang)
	partial := !allDone || ctx.Err() != nil

	// The summary step gets its own short, independent deadline: a timed-
	// out research ctx must not also block the final wrap-up.
	sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sysSum, userSum := summaryPrompt(req.Topic, subs)
	sumRaw, err := askJSONRetry(sctx, deps.Model, sysSum, userSum, "research_summary", summarySchema(), validateSummary)
	var sum summary
	if err == nil {
		_ = json.Unmarshal(sumRaw, &sum)
	} else {
		sum.Summary = i18n.T(req.Lang, "research.summary_incomplete")
	}

	searches, pages := bud.counts()
	report := Report{
		Lang:  req.Lang,
		Topic: req.Topic, Title: req.Topic, Summary: sum.Summary, ComparisonNote: sum.ComparisonNote,
		Subreports: subs, Sources: usedSources(subs), Sensitive: IsSensitiveTopic(req.Topic, req.Details),
		Partial: partial, SearchesUsed: searches, PagesFetched: pages,
	}
	if sum.Table != nil {
		report.TableHeaders, report.TableRows = sum.Table.Headers, sum.Table.Rows
	}
	return report, nil
}

// usedSources is the union of every subquestion's actually-fetched sources
// (deduplicated by citation number, which is already globally unique via
// sourceRegistry) — not every URL a search ever turned up, only the ones
// that were read and offered to an answer call.
func usedSources(subs []SubReport) []Source {
	seen := map[int]bool{}
	var out []Source
	for _, sr := range subs {
		for _, s := range sr.Sources {
			if !seen[s.N] {
				seen[s.N] = true
				out = append(out, s)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

// processSubquestion runs every query for one subquestion, fetches up to
// SourcesPerQuestion pages from the results (respecting the shared budget),
// and writes the subquestion's answer from whatever text it got — never an
// error on its own (a subquestion with no sources still gets an honest
// "nothing found" answer, matching задача 34's quality rule).
func processSubquestion(ctx context.Context, deps Deps, pc *pageClient, bud *budget, reg *sourceRegistry, topic, question string, queries []string, lang string) SubReport {
	var candidates []*Source
	seen := map[string]bool{}
	for _, q := range queries {
		if ctx.Err() != nil {
			break
		}
		if !bud.useSearch() {
			break
		}
		results, err := deps.Search(ctx, q)
		if err != nil {
			continue
		}
		for _, r := range results {
			if r.URL == "" || seen[r.URL] {
				continue
			}
			seen[r.URL] = true
			candidates = append(candidates, reg.getOrCreate(r.URL, r.Title))
		}
	}

	texts := map[int]string{}
	var used []Source
	for _, src := range candidates {
		if len(used) >= SourcesPerQuestion || ctx.Err() != nil {
			break
		}
		if !bud.usePage() {
			break
		}
		text, ok, _, err := pc.fetchPage(ctx, src.URL)
		if err != nil || !ok {
			continue
		}
		texts[src.N] = text
		used = append(used, *src)
	}

	system, user := answerPrompt(topic, question, used, texts)
	raw, err := askJSONRetry(ctx, deps.Model, system, user, "research_answer", answerSchema(), validateAnswer)
	if err != nil {
		return SubReport{Question: question, Answer: i18n.T(lang, "research.subquestion_answer_failed", err.Error()), Sources: used}
	}
	var a subanswer
	_ = json.Unmarshal(raw, &a)
	return SubReport{Question: question, Answer: a.Answer, Contradictions: a.Contradictions, Sources: used}
}
