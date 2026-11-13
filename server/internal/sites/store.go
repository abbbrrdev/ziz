// Package sites persists and serves the data behind Ziz mini-sites.
// Templates deliberately live in the separate templates package; this package
// only stores validated content, handles replies and exposes it to HTTP/tools.
package sites

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/sites/templates"
)

var (
	ErrNotFound = errors.New("site not found")
	ErrOwner    = errors.New("site belongs to another person")
)

// Site is one private owner-controlled mini-site. Owner is the stable chat
// handle (tg:, wa: or iMessage address), never a display name.
type Site struct {
	ID        string                `json:"id"`
	Slug      string                `json:"slug"`
	Owner     string                `json:"owner"`
	Content   templates.SiteContent `json:"content"`
	CreatedAt time.Time             `json:"created_at"`
	UpdatedAt time.Time             `json:"updated_at"`
	Published bool                  `json:"published"`
}

// RSVP is private attendee data. It is never included in a public render.
type RSVP struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Answer    string    `json:"answer"`
	Guests    int       `json:"guests"`
	Wish      string    `json:"wish"`
	CreatedAt time.Time `json:"created_at"`
}

type disk struct {
	Sites []Site            `json:"sites"`
	RSVPs map[string][]RSVP `json:"rsvps"`
}

// Store writes data/sites.json atomically. No media bytes are kept here:
// SiteContent only contains already-uploaded, safe HTTPS media URLs.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
	now  func() time.Time
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "sites.json"), disk: disk{RSVPs: map[string][]RSVP{}}, now: time.Now}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	if s.disk.RSVPs == nil {
		s.disk.RSVPs = map[string][]RSVP{}
	}
	for i := range s.disk.Sites {
		s.disk.Sites[i].Content = normalizeContent(s.disk.Sites[i].Content, s.disk.Sites[i].Content.Kind)
	}
	return s, nil
}

func (s *Store) Create(owner string, content templates.SiteContent) (Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if owner == "" {
		return Site{}, errors.New("site owner is required")
	}
	content = normalizeContent(content, content.Kind)
	now := s.now().UTC()
	id, err := randomID(16)
	if err != nil {
		return Site{}, err
	}
	var slug string
	for {
		slug, err = randomID(10) // 80 random bits; short but not enumerable.
		if err != nil {
			return Site{}, err
		}
		if s.bySlugLocked(slug) < 0 {
			break
		}
	}
	v := Site{ID: id, Slug: slug, Owner: owner, Content: cloneContent(content), CreatedAt: now, UpdatedAt: now, Published: true}
	s.disk.Sites = append(s.disk.Sites, v)
	if err := s.saveLocked(); err != nil {
		return Site{}, err
	}
	return cloneSite(v), nil
}

func (s *Store) GetPublished(slug string) (Site, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published {
		return Site{}, false
	}
	return cloneSite(s.disk.Sites[i]), true
}

func (s *Store) Get(owner, slug string) (Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 {
		return Site{}, ErrNotFound
	}
	if s.disk.Sites[i].Owner != owner {
		return Site{}, ErrOwner
	}
	return cloneSite(s.disk.Sites[i]), nil
}

func (s *Store) List(owner string) []Site {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Site, 0)
	for _, v := range s.disk.Sites {
		if v.Owner == owner {
			out = append(out, cloneSite(v))
		}
	}
	return out
}

func (s *Store) Update(owner, slug string, content templates.SiteContent) (Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 {
		return Site{}, ErrNotFound
	}
	if s.disk.Sites[i].Owner != owner {
		return Site{}, ErrOwner
	}
	content = normalizeContent(content, s.disk.Sites[i].Content.Kind)
	s.disk.Sites[i].Content, s.disk.Sites[i].UpdatedAt = cloneContent(content), s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return Site{}, err
	}
	return cloneSite(s.disk.Sites[i]), nil
}

// Hide removes a site's public route but retains it and its RSVP records for
// the owner. A later unhide can be added without changing on-disk data.
func (s *Store) Hide(owner, slug string) (Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 {
		return Site{}, ErrNotFound
	}
	if s.disk.Sites[i].Owner != owner {
		return Site{}, ErrOwner
	}
	s.disk.Sites[i].Published, s.disk.Sites[i].UpdatedAt = false, s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return Site{}, err
	}
	return cloneSite(s.disk.Sites[i]), nil
}

func (s *Store) AddRSVP(slug string, r RSVP) (Site, RSVP, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published {
		return Site{}, RSVP{}, ErrNotFound
	}
	if err := validateRSVP(r); err != nil {
		return Site{}, RSVP{}, err
	}
	r.Name, r.Wish = strings.TrimSpace(r.Name), strings.TrimSpace(r.Wish)
	id, err := randomID(12)
	if err != nil {
		return Site{}, RSVP{}, err
	}
	r.ID, r.CreatedAt = id, s.now().UTC()
	s.disk.RSVPs[slug] = append(s.disk.RSVPs[slug], r)
	if err := s.saveLocked(); err != nil {
		return Site{}, RSVP{}, err
	}
	return cloneSite(s.disk.Sites[i]), r, nil
}

func validateRSVP(r RSVP) error {
	if strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 80 {
		return errors.New("RSVP name must be 1–80 characters")
	}
	if r.Answer != "yes" && r.Answer != "maybe" && r.Answer != "no" {
		return errors.New("RSVP answer must be yes, maybe or no")
	}
	if r.Guests < 1 || r.Guests > 20 {
		return errors.New("RSVP guests must be 1–20")
	}
	if utf8.RuneCountInString(r.Wish) > 600 {
		return errors.New("RSVP wish must be at most 600 characters")
	}
	return nil
}

func (s *Store) RSVPs(owner, slug string) ([]RSVP, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 {
		return nil, ErrNotFound
	}
	if s.disk.Sites[i].Owner != owner {
		return nil, ErrOwner
	}
	return append([]RSVP(nil), s.disk.RSVPs[slug]...), nil
}

func (s *Store) bySlugLocked(slug string) int {
	for i := range s.disk.Sites {
		if s.disk.Sites[i].Slug == slug {
			return i
		}
	}
	return -1
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.disk, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func randomID(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("sites: random id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func cloneSite(v Site) Site { v.Content = cloneContent(v.Content); return v }

func cloneContent(in templates.SiteContent) templates.SiteContent {
	out := in
	out.DressColors = append([]string(nil), in.DressColors...)
	out.Program = append([]templates.ProgramItem(nil), in.Program...)
	out.Notes = append([]templates.Note(nil), in.Notes...)
	out.Photos = append([]templates.Photo(nil), in.Photos...)
	out.Socials = append([]string(nil), in.Socials...)
	out.MenuSections = make([]templates.MenuSection, len(in.MenuSections))
	for i, section := range in.MenuSections {
		out.MenuSections[i] = section
		out.MenuSections[i].Items = append([]templates.MenuItem(nil), section.Items...)
	}
	if in.Map != nil {
		m := *in.Map
		out.Map = &m
	}
	return out
}
