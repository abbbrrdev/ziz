package research

import "context"

// Limits match задача 34's own numbers — enforced by budget (budget.go),
// shared across all subquestions since they run concurrently.
const (
	MaxSearches        = 40 // search queries per research, across all subquestions
	MinSubquestions    = 4
	MaxSubquestions    = 8
	SourcesPerQuestion = 4 // pages actually fetched (not just search results) per subquestion, up to this many
	MaxConcurrent      = 3 // subquestions processed in parallel
)

// Request is research_start's input. MaxPages is internal/app's
// ZIZ_RESEARCH_MAX_PAGES (0 means use DefaultMaxPages). Lang
// (internal/i18n) is the requesting person's store.User.Lang — carried
// through to Report so the handful of fixed headings/fallbacks ToDocxSpec/
// ChatSummary add around the model's own (already person-language) answers
// aren't the only part of the document left in Russian.
type Request struct {
	Topic    string
	Details  string
	MaxPages int
	Lang     string
}

const DefaultMaxPages = 25

func (r Request) maxPages() int {
	if r.MaxPages > 0 {
		return r.MaxPages
	}
	return DefaultMaxPages
}

// SearchResult is one hit from the search MCP tool — internal/app parses
// the server's raw text/JSON into this shape (same idea as internal/app's
// existing shopResult for photo-shop's web_search calls) before handing it
// to this package, which never talks to MCP itself.
type SearchResult struct {
	Title   string
	URL     string
	Snippet string
}

// SearchFunc runs one web search — internal/app wires this to the
// configured "search" MCP server's web_search tool.
type SearchFunc func(ctx context.Context, query string) ([]SearchResult, error)

// plan is the plan step's strict JSON shape: 4-8 subquestions, each with
// 1-2 ready search queries (the model writes good queries directly, so
// there is no separate "think of a query" call).
type plan struct {
	Subquestions []struct {
		Question string   `json:"question"`
		Queries  []string `json:"queries"`
	} `json:"subquestions"`
}

// Source is one page actually fetched and used for a subquestion's answer
// — its index (1-based, assigned once per whole report, shared across
// subquestions via sourceRegistry) is the [N] citation readers see both
// inline and in the final "Источники" list.
type Source struct {
	N     int
	Title string
	URL   string
}

// subanswer is one subquestion's written answer — strict JSON from the
// "answer" step.
type subanswer struct {
	Answer         string `json:"answer"`
	Contradictions string `json:"contradictions,omitempty"`
}

// SubReport is one subquestion plus its answer and the sources it cites,
// assembled after the answer step.
type SubReport struct {
	Question       string
	Answer         string
	Contradictions string
	Sources        []Source
}

// summary is the final synthesis step's strict JSON shape.
type summary struct {
	Summary        string `json:"summary"`
	ComparisonNote string `json:"comparison_note,omitempty"`
	Table          *struct {
		Headers []string   `json:"headers"`
		Rows    [][]string `json:"rows"`
	} `json:"table,omitempty"`
}

// Report is Run's final result — everything report.go needs to build a
// docgen.DocxSpec, and everything internal/app needs for the short chat
// summary.
type Report struct {
	Lang           string
	Topic          string
	Title          string
	Summary        string
	ComparisonNote string
	TableHeaders   []string
	TableRows      [][]string
	Subreports     []SubReport
	Sources        []Source // only sources actually fetched and offered to an answer call, in citation order
	Sensitive      bool     // медицинская/юридическая/финансовая тема — задача 34's disclaimer line
	Partial        bool     // timed out before every subquestion finished
	SearchesUsed   int
	PagesFetched   int
}
