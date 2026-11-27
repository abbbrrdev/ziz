// Package docstore persists the documents Ziz generates (задача 30):
// per-owner metadata in data/docs.json (atomic write, same pattern as
// sites.json/helpers.json) plus a spec.json and rendered file per document
// under data/docs/<id>/. internal/docgen does the actual rendering; this
// package only owns storage, TTL and the download token.
package docstore

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/docgen"
)

const (
	DefaultTTL          = 30 * 24 * time.Hour
	defaultPerUserLimit = 20
)

var (
	ErrNotFound = errors.New("document not found")
	ErrOwner    = errors.New("document belongs to another person")
)

// Doc is one generated document's metadata. The rendered bytes and spec
// live on disk next to it, never in this struct or in docs.json.
type Doc struct {
	ID        string      `json:"id"`
	Token     string      `json:"token"`
	Owner     string      `json:"owner"`
	Kind      docgen.Kind `json:"kind"`
	Title     string      `json:"title"`
	Filename  string      `json:"filename"`
	Summary   string      `json:"summary"`
	SizeBytes int         `json:"size_bytes"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	ExpiresAt time.Time   `json:"expires_at"`
}

type disk struct {
	Docs []Doc `json:"docs"`
}

// ExportedDoc contains a person's document without its public download token.
// The bytes are supplied separately to the data-subject ZIP writer.
type ExportedDoc struct {
	Doc  Doc         `json:"doc"`
	Spec docgen.Spec `json:"spec"`
	Data []byte      `json:"-"`
}

type Store struct {
	mu   sync.Mutex
	dir  string
	path string
	key  []byte
	disk disk
	now  func() time.Time

	photosMu     sync.Mutex
	perUserLimit int
}

// Open decrypts data/docs.json and migrates every document's spec.json and
// rendered file to the same encrypted envelope (документы — личные данные,
// docs/security-audit-2026-11.md №12). Requires ZIZ_SECRET_KEY.
func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "docs.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, path: filepath.Join(dir, "docs.json"), key: append([]byte(nil), key...), now: time.Now, perUserLimit: defaultPerUserLimit}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	corruptErr, hardErr := s.loadFromBytesLocked(b, dir)
	if hardErr != nil {
		return nil, hardErr
	}
	if corruptErr != nil {
		// A corrupt optional-feature store must not block Ziz from starting —
		// same recovery as internal/sites.Open. A decrypt/write failure is a
		// hardErr above instead — not something to silently paper over.
		slog.Default().Error("docstore: corrupt store; starting empty", "path", s.path, "err", corruptErr)
		corrupt := s.path + ".corrupt-" + strconv.FormatInt(time.Now().Unix(), 10)
		if renameErr := os.Rename(s.path, corrupt); renameErr != nil {
			slog.Default().Error("docstore: preserve corrupt store", "path", s.path, "err", renameErr)
		}
		s.disk = disk{}
		return s, nil
	}
	if err := s.migrateBlobsLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetPerUserLimit overrides the default cap on active (non-expired)
// documents per owner, matching ZIZ_DOCS_PER_USER.
func (s *Store) SetPerUserLimit(n int) {
	if n > 0 {
		s.perUserLimit = n
	}
}

func (s *Store) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "docstore-index", s.disk)
}

func (s *Store) blobDir(id string) string  { return filepath.Join(s.dir, "docs", id) }
func (s *Store) specPath(id string) string { return filepath.Join(s.blobDir(id), "spec.json") }
func (s *Store) filePath(id string, kind docgen.Kind) string {
	return filepath.Join(s.blobDir(id), "file"+extensionFor(kind))
}

// cleanExpiredLocked removes every document past its TTL, freeing its blob
// directory. Called at every mutating/listing entry point — the same
// access-triggered cleanup internal/sites uses for pending photos.
func (s *Store) cleanExpiredLocked(now time.Time) {
	kept := s.disk.Docs[:0]
	for _, d := range s.disk.Docs {
		if now.After(d.ExpiresAt) {
			if err := os.RemoveAll(s.blobDir(d.ID)); err != nil {
				slog.Default().Warn("docstore: remove expired blob", "id", d.ID, "err", err)
			}
			continue
		}
		kept = append(kept, d)
	}
	s.disk.Docs = kept
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// render dispatches to the right docgen renderer, resolving any pptx photo
// references through this store's own pending-photo cache first.
func (s *Store) render(owner string, spec docgen.Spec, title string) ([]byte, error) {
	switch spec.Kind {
	case docgen.Xlsx:
		return docgen.RenderXlsx(*spec.Xlsx)
	case docgen.Docx:
		return docgen.RenderDocx(*spec.Docx, title)
	case docgen.Pptx:
		ids := make([]string, 0, len(spec.Pptx.Slides))
		for _, sl := range spec.Pptx.Slides {
			if sl.PhotoID != "" {
				ids = append(ids, sl.PhotoID)
			}
		}
		photos, err := s.ResolvePhotos(owner, ids)
		if err != nil {
			return nil, err
		}
		return docgen.RenderPptx(*spec.Pptx, photos)
	default:
		return nil, fmt.Errorf("неизвестный тип документа %q", spec.Kind)
	}
}

func (s *Store) writeBlob(id string, kind docgen.Kind, spec docgen.Spec, data []byte) error {
	if err := os.MkdirAll(s.blobDir(id), 0o700); err != nil {
		return err
	}
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if err := crypt.SaveBytes(s.specPath(id), s.key, "docstore-spec", specJSON); err != nil {
		return err
	}
	return crypt.SaveBytes(s.filePath(id, kind), s.key, "docstore-file", data)
}

// Create validates, renders and stores a brand-new document. It returns
// the rendered bytes too, so the caller can deliver the file to chat
// without reading it back from disk.
func (s *Store) Create(owner, title string, spec docgen.Spec) (Doc, []byte, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return Doc{}, nil, errors.New("неизвестный владелец документа")
	}
	if err := docgen.Validate(spec); err != nil {
		return Doc{}, nil, err
	}
	data, err := s.render(owner, spec, title)
	if err != nil {
		return Doc{}, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanExpiredLocked(now)
	active := 0
	for _, d := range s.disk.Docs {
		if d.Owner == owner {
			active++
		}
	}
	if active >= s.perUserLimit {
		return Doc{}, nil, fmt.Errorf("уже %d активных документов (максимум %d) — удали старый (doc_delete) и попробуй снова", active, s.perUserLimit)
	}

	id, err := randomID()
	if err != nil {
		return Doc{}, nil, err
	}
	token, err := randomID()
	if err != nil {
		return Doc{}, nil, err
	}
	if err := s.writeBlob(id, spec.Kind, spec, data); err != nil {
		return Doc{}, nil, err
	}
	doc := Doc{
		ID: id, Token: token, Owner: owner, Kind: spec.Kind, Title: title,
		Filename: buildFilename(title, spec.Kind, now), Summary: summarize(spec),
		SizeBytes: len(data), CreatedAt: now, UpdatedAt: now, ExpiresAt: now.Add(DefaultTTL),
	}
	s.disk.Docs = append(s.disk.Docs, doc)
	if err := s.saveLocked(); err != nil {
		_ = os.RemoveAll(s.blobDir(id))
		return Doc{}, nil, err
	}
	return doc, data, nil
}

// maxRowsForFullReplace caps a whole-spec doc_update for xlsx — задача 30
// доработка: a bigger table must go through UpdatePatch instead, so editing
// a 3000-row sheet never means resending all 3000 rows just to add one.
// docx/pptx and doc_create (the only way to get a big sheet onto disk in
// the first place) are not limited by this.
const maxRowsForFullReplace = 200

// Update re-renders an existing document in place: same id, same token (so
// a previously shared download link keeps working), refreshed TTL. An
// empty title keeps the current one.
func (s *Store) Update(owner, id, title string, spec docgen.Spec) (Doc, []byte, error) {
	if err := docgen.Validate(spec); err != nil {
		return Doc{}, nil, err
	}
	if spec.Kind == docgen.Xlsx {
		for _, sh := range spec.Xlsx.Sheets {
			if len(sh.Rows) > maxRowsForFullReplace {
				return Doc{}, nil, fmt.Errorf("на листе %q %d строк — это больше %d, присылать весь spec целиком при правке слишком дорого; "+
					"используй patch-операции (add_rows/update_cells/delete_rows/…)", sh.Name, len(sh.Rows), maxRowsForFullReplace)
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanExpiredLocked(now)
	idx, err := s.findLocked(owner, id)
	if err != nil {
		return Doc{}, nil, err
	}
	doc := s.disk.Docs[idx]
	if strings.TrimSpace(title) != "" {
		doc.Title = title
	}
	if doc.Kind != spec.Kind {
		return Doc{}, nil, fmt.Errorf("нельзя изменить тип документа (%s → %s) — создай новый", doc.Kind, spec.Kind)
	}
	return s.finishUpdateLocked(doc, idx, owner, spec, now)
}

// UpdatePatch applies xlsx patch ops to the stored spec and re-renders —
// the big-table counterpart to Update's full-spec replace (задача 30
// доработка). Only xlsx documents support patching.
func (s *Store) UpdatePatch(owner, id, title string, ops []docgen.XlsxPatchOp) (Doc, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanExpiredLocked(now)
	idx, err := s.findLocked(owner, id)
	if err != nil {
		return Doc{}, nil, err
	}
	doc := s.disk.Docs[idx]
	if doc.Kind != docgen.Xlsx {
		return Doc{}, nil, fmt.Errorf("patch-операции доступны только для xlsx, а этот документ — %s", doc.Kind)
	}
	raw, err := crypt.LoadBytes(s.specPath(doc.ID), s.key, "docstore-spec")
	if err != nil {
		return Doc{}, nil, err
	}
	var spec docgen.Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return Doc{}, nil, err
	}
	if spec.Xlsx == nil {
		return Doc{}, nil, fmt.Errorf("повреждённый spec документа %s", id)
	}
	if err := docgen.ApplyXlsxPatch(spec.Xlsx, ops); err != nil {
		return Doc{}, nil, err
	}
	if strings.TrimSpace(title) != "" {
		doc.Title = title
	}
	return s.finishUpdateLocked(doc, idx, owner, spec, now)
}

// finishUpdateLocked renders spec, writes it to disk and refreshes doc's
// metadata/TTL in place — the shared tail of Update and UpdatePatch, which
// differ only in how they arrive at the new spec. Caller holds s.mu.
func (s *Store) finishUpdateLocked(doc Doc, idx int, owner string, spec docgen.Spec, now time.Time) (Doc, []byte, error) {
	data, err := s.render(owner, spec, doc.Title)
	if err != nil {
		return Doc{}, nil, err
	}
	if err := s.writeBlob(doc.ID, doc.Kind, spec, data); err != nil {
		return Doc{}, nil, err
	}
	doc.Filename = buildFilename(doc.Title, doc.Kind, doc.CreatedAt)
	doc.Summary = summarize(spec)
	doc.SizeBytes = len(data)
	doc.UpdatedAt = now
	doc.ExpiresAt = now.Add(DefaultTTL)
	s.disk.Docs[idx] = doc
	if err := s.saveLocked(); err != nil {
		return Doc{}, nil, err
	}
	return doc, data, nil
}

func (s *Store) findLocked(owner, id string) (int, error) {
	for i, d := range s.disk.Docs {
		if d.ID == id {
			if d.Owner != owner {
				return 0, ErrOwner
			}
			return i, nil
		}
	}
	return 0, ErrNotFound
}

// Get returns a document's metadata plus its stored spec, so the model can
// patch specific fields and send the whole spec back via Update.
func (s *Store) Get(owner, id string) (Doc, docgen.Spec, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanExpiredLocked(s.now())
	idx, err := s.findLocked(owner, id)
	if err != nil {
		return Doc{}, docgen.Spec{}, err
	}
	doc := s.disk.Docs[idx]
	raw, err := crypt.LoadBytes(s.specPath(doc.ID), s.key, "docstore-spec")
	if err != nil {
		return Doc{}, docgen.Spec{}, err
	}
	var spec docgen.Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return Doc{}, docgen.Spec{}, err
	}
	return doc, spec, nil
}

// List returns an owner's active documents, newest first.
func (s *Store) List(owner string) []Doc {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanExpiredLocked(s.now())
	out := make([]Doc, 0, len(s.disk.Docs))
	for _, d := range s.disk.Docs {
		if d.Owner == owner {
			out = append(out, d)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// Delete removes a document and its blob directory for good.
func (s *Store) Delete(owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.findLocked(owner, id)
	if err != nil {
		return err
	}
	doc := s.disk.Docs[idx]
	s.disk.Docs = append(s.disk.Docs[:idx], s.disk.Docs[idx+1:]...)
	if err := s.saveLocked(); err != nil {
		return err
	}
	return os.RemoveAll(s.blobDir(doc.ID))
}

// Export returns only this owner's active document metadata, source spec and
// rendered bytes. Public download tokens are bearer secrets and never leave
// the server as part of a personal data export.
func (s *Store) Export(owner string) ([]ExportedDoc, error) {
	docs := s.List(owner)
	out := make([]ExportedDoc, 0, len(docs))
	for _, meta := range docs {
		doc, spec, err := s.Get(owner, meta.ID)
		if err != nil {
			return nil, err
		}
		data, err := crypt.LoadBytes(s.filePath(doc.ID, doc.Kind), s.key, "docstore-file")
		if err != nil {
			return nil, err
		}
		doc.Token = ""
		out = append(out, ExportedDoc{Doc: doc, Spec: spec, Data: data})
	}
	return out, nil
}

// DeleteAll removes every document and its blob directory for one owner.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	s.cleanExpiredLocked(s.now())
	var deleted []Doc
	kept := s.disk.Docs[:0]
	for _, doc := range s.disk.Docs {
		if doc.Owner == owner {
			deleted = append(deleted, doc)
			continue
		}
		kept = append(kept, doc)
	}
	if len(deleted) > 0 {
		s.disk.Docs = kept
		if err := s.saveLocked(); err != nil {
			s.mu.Unlock()
			return 0, err
		}
	}
	s.mu.Unlock()
	for _, doc := range deleted {
		if err := os.RemoveAll(s.blobDir(doc.ID)); err != nil {
			return len(deleted), err
		}
	}
	return len(deleted), nil
}

// GetByToken serves the public, unguessable download link — no owner check,
// matching internal/sites' slug-based public access.
func (s *Store) GetByToken(token string) (Doc, []byte, error) {
	s.mu.Lock()
	now := s.now()
	s.cleanExpiredLocked(now)
	var doc Doc
	found := false
	for _, d := range s.disk.Docs {
		if d.Token == token {
			doc, found = d, true
			break
		}
	}
	s.mu.Unlock()
	if !found {
		return Doc{}, nil, ErrNotFound
	}
	data, err := crypt.LoadBytes(s.filePath(doc.ID, doc.Kind), s.key, "docstore-file")
	if err != nil {
		return Doc{}, nil, err
	}
	return doc, data, nil
}
