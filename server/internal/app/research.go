package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/research"
	"github.com/rauan/ziz/internal/usage"
)

// registerResearchRoutes wires задача 34's research_start tool — a new,
// independent registration (unlike registerDocsRoutes it needs no HTTP
// route of its own), kept in its own file/call site so neither it nor
// registerDocsRoutes has to know about the other. Builds its own
// *docManager pointed at the same store/router that registerDocsRoutes
// uses — a second docManager value is cheap (no state beyond references)
// and keeps this registration free of any ordering dependency on
// registerDocsRoutes having run first.
func (a *app) registerResearchRoutes(r router) error {
	if !a.cfg.Research {
		return nil
	}
	if a.docStore == nil {
		return errors.New("ZIZ_RESEARCH включён, но docStore не инициализирован (нужен ZIZ_DOCS=on)")
	}
	docs := newDocManager(a, r, a.docStore)
	gen := newGenModels(a.cfg, a.log, a.usage) // задача 30b's cloud-first router, reused as-is for research
	search := newResearchSearcher(a.mcpServers)
	if search == nil {
		a.log.Warn("research: no configured \"search\" MCP server with web_search — every research will find nothing")
	}
	m := newResearchManager(a, r, docs, gen.factual, search, a.cfg.ResearchMaxPages, a.cfg.ResearchTimeout)
	a.agent.SetResearchActions(m)
	return nil
}

// researchManager implements agent.ResearchActions. One research per owner
// at a time — a second research_start while one is running gets a clear
// "wait for the first" error instead of silently racing delivery.
type researchManager struct {
	a        *app
	r        router
	docs     *docManager
	model    research.Model
	search   *researchSearcher
	maxPages int
	timeout  time.Duration

	mu     sync.Mutex
	active map[string]bool
}

func newResearchManager(a *app, r router, docs *docManager, model research.Model, search *researchSearcher, maxPages int, timeout time.Duration) *researchManager {
	return &researchManager{a: a, r: r, docs: docs, model: model, search: search, maxPages: maxPages, timeout: timeout, active: map[string]bool{}}
}

func (m *researchManager) Start(_ context.Context, owner string, req research.Request) error {
	m.mu.Lock()
	if m.active[owner] {
		m.mu.Unlock()
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] research already running for this person — wait for the report, then start a new one")
	}
	m.active[owner] = true
	m.mu.Unlock()

	req.MaxPages = m.maxPages
	go m.run(owner, req)
	return nil
}

// run is the background job задача 34 asks for ("сразу отвечает... работа
// фоном") — detached from the tool call's own context (which dies with the
// incoming message's request) with its own ZIZ_RESEARCH_TIMEOUT deadline.
func (m *researchManager) run(owner string, req research.Request) {
	defer func() {
		m.mu.Lock()
		delete(m.active, owner)
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	ctx = usage.With(ctx, owner, usage.FeatureResearch)

	lang := m.a.userLang(owner)
	req.Lang = lang
	report, err := research.Run(ctx, research.Deps{Model: m.model, Search: m.search.Search}, req)
	if err != nil {
		m.a.log.Warn("research: run failed", "owner", owner, "err", err)
		_ = m.r.Send(context.Background(), owner, i18n.T(lang, "research.run_failed", err.Error()))
		return
	}
	_ = m.r.Send(context.Background(), owner, report.ChatSummary())
	spec := docgen.Spec{Kind: docgen.Docx, Docx: report.ToDocxSpec()}
	if _, err := m.docs.Create(context.Background(), owner, report.Title, spec); err != nil {
		m.a.log.Warn("research: deliver report", "owner", owner, "err", err)
	}
}
