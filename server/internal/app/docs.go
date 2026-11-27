package app

import (
	"context"
	"fmt"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
)

// startDocStore opens data/docs.json (задача 30). Unlike sites/helpers it is
// not called from main.go's New(): opening the store has nothing to do
// before serve.go's registerDocsRoutes anyway, which also needs the full
// router for newDocManager — one less thing keeping main.go near its own
// line-limit edge.
func (a *app) startDocStore(cfg *config.Config) error {
	store, err := docstore.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("docs: %w", err)
	}
	store.SetPerUserLimit(cfg.DocsPerUser)
	a.docStore = store
	return nil
}

// docManager implements agent.DocsActions (задача 30): internal/docstore
// owns storage/rendering, this type only adds the two things that need the
// rest of the app — the public download URL and delivering the rendered
// file to chat as a document attachment before the model ever answers.
type docManager struct {
	a     *app
	r     router
	store *docstore.Store

	// Set once by SetGenerate (задача 30b), nil until then — doc_generate
	// returns a clear "выключено" error rather than a nil-pointer panic.
	gen      genModels
	search   *docFactSearcher
	progress ProgressNotify
}

// newDocManager is built in serve.go, once the full router (tg/wa/im
// channels) exists — same timing as newPhotoManager.
func newDocManager(a *app, r router, store *docstore.Store) *docManager {
	return &docManager{a: a, r: r, store: store}
}

// ProgressNotify lets app send a short transient status message without
// coupling docManager to a specific channel — same shape and purpose as
// internal/sites' ProgressNotify ("Собираю сайт…").
type ProgressNotify func(ctx context.Context, owner, text string)

func (m *docManager) SetProgressNotify(fn ProgressNotify) { m.progress = fn }

func (m *docManager) notifyProgress(ctx context.Context, owner, text string) {
	if m.progress != nil {
		m.progress(ctx, owner, text)
	}
}

func (m *docManager) Create(ctx context.Context, owner, title string, spec docgen.Spec) (agent.DocResult, error) {
	doc, data, err := m.store.Create(owner, title, spec)
	if err != nil {
		return agent.DocResult{}, err
	}
	return m.deliver(ctx, owner, doc, data), nil
}

func (m *docManager) Update(ctx context.Context, owner, id, title string, spec docgen.Spec) (agent.DocResult, error) {
	doc, data, err := m.store.Update(owner, id, title, spec)
	if err != nil {
		return agent.DocResult{}, err
	}
	return m.deliver(ctx, owner, doc, data), nil
}

func (m *docManager) UpdatePatch(ctx context.Context, owner, id, title string, ops []docgen.XlsxPatchOp) (agent.DocResult, error) {
	doc, data, err := m.store.UpdatePatch(owner, id, title, ops)
	if err != nil {
		return agent.DocResult{}, err
	}
	return m.deliver(ctx, owner, doc, data), nil
}

// deliver sends the rendered file as a document attachment. A delivery
// failure (e.g. a text-only channel) does not fail the whole call — the
// document still exists and its download URL still works, see задача 30
// point 2 ("если канал не умеет — отправляй только ссылку").
func (m *docManager) deliver(ctx context.Context, owner string, doc docstore.Doc, data []byte) agent.DocResult {
	if err := m.r.SendDocument(ctx, owner, doc.Filename, data); err != nil {
		m.a.log.Warn("docs: send document", "owner", owner, "id", doc.ID, "err", err)
	}
	return m.toResult(doc)
}

func (m *docManager) toResult(doc docstore.Doc) agent.DocResult {
	return agent.DocResult{
		ID: doc.ID, Kind: string(doc.Kind), Title: doc.Title, Filename: doc.Filename,
		URL:       m.a.cfg.PublicURL + "/d/" + doc.Token,
		Summary:   doc.Summary,
		SizeKB:    docSizeKB(doc.SizeBytes),
		CreatedAt: doc.CreatedAt.Format("2006-01-02"),
		ExpiresAt: doc.ExpiresAt.Format("2006-01-02"),
	}
}

// docSizeKB uses binary kilobytes and the same upward rounding a messenger
// uses for a file size, so the tool result and the OG preview agree.
func docSizeKB(size int) int {
	if size <= 0 {
		return 0
	}
	return (size + 1023) / 1024
}

func (m *docManager) Get(owner, id string) (agent.DocResult, docgen.Spec, error) {
	doc, spec, err := m.store.Get(owner, id)
	if err != nil {
		return agent.DocResult{}, docgen.Spec{}, err
	}
	return m.toResult(doc), spec, nil
}

// Find looks up rows for doc_find — read-only, no re-render/re-delivery,
// unlike Create/Update/UpdatePatch.
func (m *docManager) Find(owner, id, sheet, query, column string) (agent.DocFindResult, error) {
	_, spec, err := m.store.Get(owner, id)
	if err != nil {
		return agent.DocFindResult{}, err
	}
	if spec.Kind != docgen.Xlsx {
		return agent.DocFindResult{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] doc_find only works with xlsx, but this document is %s", spec.Kind)
	}
	matches, total, err := docgen.FindRows(*spec.Xlsx, sheet, query, column)
	if err != nil {
		return agent.DocFindResult{}, err
	}
	return agent.DocFindResult{Matches: matches, TotalMatches: total}, nil
}

func (m *docManager) List(owner string) []agent.DocResult {
	docs := m.store.List(owner)
	out := make([]agent.DocResult, len(docs))
	for i, d := range docs {
		out[i] = m.toResult(d)
	}
	return out
}

func (m *docManager) Delete(owner, id string) error { return m.store.Delete(owner, id) }

func (m *docManager) PendingPhotos(owner string) []docstore.PendingPhoto {
	list, err := m.store.ListPendingPhotos(owner)
	if err != nil {
		m.a.log.Warn("docs: list pending photos", "owner", owner, "err", err)
		return nil
	}
	return list
}
