// Package mydata builds and temporarily stores data-subject exports. It has
// no knowledge of individual product stores: app supplies already-safe JSON
// sections and owned files.
package mydata

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const ArchiveTTL = 24 * time.Hour

type File struct {
	Name string
	Data []byte
}

type Bundle struct {
	Sections map[string]any
	Files    []File
}

// BuildZIP creates a portable data export. Names are normalized so an owned
// document cannot turn into a path traversal entry inside the archive.
func BuildZIP(b Bundle) ([]byte, error) {
	buf := new(bytes.Buffer)
	z := zip.NewWriter(buf)
	keys := make([]string, 0, len(b.Sections))
	for name := range b.Sections {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		data, err := json.MarshalIndent(b.Sections[name], "", "  ")
		if err != nil {
			_ = z.Close()
			return nil, fmt.Errorf("mydata: encode %s: %w", name, err)
		}
		w, err := z.Create(cleanName("data/" + name + ".json"))
		if err != nil {
			_ = z.Close()
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			_ = z.Close()
			return nil, err
		}
	}
	for _, f := range b.Files {
		if len(f.Data) == 0 {
			continue
		}
		w, err := z.Create(cleanName(f.Name))
		if err != nil {
			_ = z.Close()
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			_ = z.Close()
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func cleanName(name string) string {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == "." || name == "" {
		return "data.json"
	}
	return name
}

type archive struct {
	Owner     string    `json:"owner"`
	Filename  string    `json:"filename"`
	ExpiresAt time.Time `json:"expires_at"`
}

type archiveDisk struct {
	Archives map[string]archive `json:"archives"`
}

type Store struct {
	mu   sync.Mutex
	dir  string
	path string
	now  func() time.Time
	rows map[string]archive
}

func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "my-data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, path: filepath.Join(dir, "archives.json"), now: time.Now, rows: map[string]archive{}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var disk archiveDisk
	if err := json.Unmarshal(b, &disk); err != nil {
		return nil, fmt.Errorf("mydata: parse archive index: %w", err)
	}
	if disk.Archives != nil {
		s.rows = disk.Archives
	}
	if err := s.pruneLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) filename(token string) string { return filepath.Join(s.dir, token+".zip") }

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(archiveDisk{Archives: s.rows}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) pruneLocked() error {
	changed := false
	for token, row := range s.rows {
		if row.ExpiresAt.After(s.now()) {
			continue
		}
		_ = os.Remove(s.filename(token))
		delete(s.rows, token)
		changed = true
	}
	if changed {
		return s.saveLocked()
	}
	return nil
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Put persists an already-built archive and returns an opaque bearer token.
func (s *Store) Put(owner, filename string, data []byte) (string, error) {
	if strings.TrimSpace(owner) == "" || len(data) == 0 {
		return "", errors.New("mydata: owner and archive are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.pruneLocked(); err != nil {
		return "", err
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(s.filename(token), data, 0o600); err != nil {
		return "", err
	}
	s.rows[token] = archive{Owner: owner, Filename: filepath.Base(filename), ExpiresAt: s.now().Add(ArchiveTTL)}
	if err := s.saveLocked(); err != nil {
		_ = os.Remove(s.filename(token))
		delete(s.rows, token)
		return "", err
	}
	return token, nil
}

// Get returns an unexpired archive. Downloading does not consume the link:
// the person may need to retry a channel/browser download during its TTL.
func (s *Store) Get(token string) (string, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.pruneLocked(); err != nil {
		return "", nil, err
	}
	row, ok := s.rows[token]
	if !ok {
		return "", nil, errors.New("mydata: archive not found or expired")
	}
	b, err := os.ReadFile(s.filename(token))
	if err != nil {
		return "", nil, err
	}
	return row.Filename, b, nil
}

// DeleteOwner also removes an export created shortly before a full erasure.
func (s *Store) DeleteOwner(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for token, row := range s.rows {
		if row.Owner != owner {
			continue
		}
		if err := os.Remove(s.filename(token)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
		delete(s.rows, token)
		removed++
	}
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}

func Copy(w io.Writer, data []byte) error {
	_, err := w.Write(data)
	return err
}
