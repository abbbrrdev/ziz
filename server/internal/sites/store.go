// Package sites persists and serves the data behind Ziz mini-sites.
// Templates deliberately live in the separate templates package; this package
// only stores validated content, handles replies and exposes it to HTTP/tools.
package sites

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/sites/templates"
)

var (
	ErrNotFound = errors.New("site not found")
	ErrOwner    = errors.New("site belongs to another person")
	ErrRSVPFull = errors.New("site RSVP limit reached")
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
	// RSVPCapNotified makes the "500 replies" owner notice durable: retries
	// and restarts must not turn a full invitation into a notification storm.
	RSVPCapNotified bool `json:"rsvp_cap_notified,omitempty"`
	// RedirectURL, when set, sends GET /i/{slug} elsewhere instead of
	// rendering Content — see redirect.go.
	RedirectURL string `json:"redirect_url,omitempty"`
	// ExpiresAt, when set (задача 50's meetup pages — see meetup.go), makes
	// the site 404 like an unknown slug once reached, without deleting its
	// data. Zero value (the default for the other six Kinds) never expires.
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

// RSVP is private attendee data. It is never included in a public render.
type RSVP struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Answer    string    `json:"answer"`
	Guests    int       `json:"guests"`
	Wish      string    `json:"wish"`
	CreatedAt time.Time `json:"created_at"`
	// Token identifies a returning browser (localStorage, see meetup.html) so
	// an edited reply updates in place even if the guest also changed their
	// typed name. Meetup only (задача 50) — empty, and ignored, for the other
	// six Kinds, which keep deduping by name alone.
	Token string `json:"token,omitempty"`
	// Options/CanHost/HostNote are Meetup-only (задача 50): which of the
	// organizer's evening options this guest can make, and whether they
	// offer their place instead of a venue. Zero value for every other Kind.
	Options  []string `json:"options,omitempty"`
	CanHost  bool     `json:"can_host,omitempty"`
	HostNote string   `json:"host_note,omitempty"`
}

type disk struct {
	Sites []Site            `json:"sites"`
	RSVPs map[string][]RSVP `json:"rsvps"`
}

// ExportedSite is a private owner export. RSVP data belongs to the person
// who created the site, while media bytes are kept out of JSON.
type ExportedSite struct {
	Site  Site              `json:"site"`
	RSVPs []RSVP            `json:"rsvps,omitempty"`
	Media map[string][]byte `json:"-"`
}

// Store writes data/sites.json atomically and encrypted — RSVP names,
// wishes and host offers are personal (docs/security-audit-2026-11.md №12).
// No media bytes are kept here: SiteContent only contains already-uploaded,
// safe HTTPS media URLs.
type Store struct {
	mu        sync.Mutex
	path      string
	mediaDir  string
	key       []byte
	disk      disk
	now       func() time.Time
	writeFile func(string, []byte, os.FileMode) error
	rename    func(string, string) error
	corrupt   bool
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "sites.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "sites.json"), mediaDir: filepath.Join(dir, "sites"), key: append([]byte(nil), key...), disk: disk{RSVPs: map[string][]RSVP{}}, now: time.Now, writeFile: os.WriteFile, rename: os.Rename}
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
		// A corrupt optional feature store must never prevent the assistant from
		// starting. Keep the original bytes for recovery, after syncing them so
		// a power loss cannot turn a recoverable incident into data loss. Same
		// policy as before encryption (docs/architecture/sites.md) — only the
		// JSON-shape failure is treated this way; a decrypt/write failure is a
		// hardErr above, not something to silently paper over.
		slog.Default().Error("sites: corrupt store; starting empty", "path", s.path, "err", corruptErr)
		if f, openErr := os.Open(s.path); openErr == nil {
			if syncErr := f.Sync(); syncErr != nil {
				slog.Default().Warn("sites: fsync corrupt store", "path", s.path, "err", syncErr)
			}
			_ = f.Close()
		}
		corrupt := s.path + ".corrupt-" + strconv.FormatInt(time.Now().Unix(), 10)
		if renameErr := os.Rename(s.path, corrupt); renameErr != nil {
			slog.Default().Error("sites: preserve corrupt store", "path", s.path, "err", renameErr)
		} else {
			s.corrupt = true
		}
		return s, nil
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
	next := cloneDisk(s.disk)
	next.Sites = append(next.Sites, v)
	if err := s.saveLocked(next); err != nil {
		return Site{}, err
	}
	s.disk = next
	return cloneSite(v), nil
}

func (s *Store) GetPublished(slug string) (Site, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published {
		return Site{}, false
	}
	if exp := s.disk.Sites[i].ExpiresAt; !exp.IsZero() && !s.now().Before(exp) {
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

func (s *Store) Export(owner string) ([]ExportedSite, error) {
	sites := s.List(owner)
	out := make([]ExportedSite, 0, len(sites))
	for _, site := range sites {
		rsvps, err := s.RSVPs(owner, site.Slug)
		if err != nil {
			return nil, err
		}
		item := ExportedSite{Site: site, RSVPs: rsvps, Media: map[string][]byte{}}
		for _, photo := range site.Content.Photos {
			if data, err := s.ReadPhoto(site, photo.URL); err == nil {
				item.Media[photo.URL+".jpg"] = data
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// DeleteAll permanently removes an owner's sites, attendance records and
// uploaded media. It intentionally never touches a site owned by anyone else.
func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	var removed []Site
	next := cloneDisk(s.disk)
	next.Sites = next.Sites[:0]
	for _, site := range s.disk.Sites {
		if site.Owner == owner {
			removed = append(removed, site)
			delete(next.RSVPs, site.Slug)
			continue
		}
		next.Sites = append(next.Sites, site)
	}
	if len(removed) > 0 {
		if err := s.saveLocked(next); err != nil {
			s.mu.Unlock()
			return 0, err
		}
		s.disk = next
	}
	s.mu.Unlock()
	for _, site := range removed {
		if err := os.RemoveAll(filepath.Join(s.mediaDir, site.ID)); err != nil {
			return len(removed), err
		}
	}
	return len(removed), nil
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
	next := cloneDisk(s.disk)
	next.Sites[i].Content, next.Sites[i].UpdatedAt = cloneContent(content), s.now().UTC()
	if err := s.saveLocked(next); err != nil {
		return Site{}, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), nil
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
	next := cloneDisk(s.disk)
	next.Sites[i].Published, next.Sites[i].UpdatedAt = false, s.now().UTC()
	if err := s.saveLocked(next); err != nil {
		return Site{}, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), nil
}

func (s *Store) AddRSVP(slug string, r RSVP) (Site, RSVP, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published {
		return Site{}, RSVP{}, ErrNotFound
	}
	content := s.disk.Sites[i].Content
	if err := validateRSVP(r, content); err != nil {
		return Site{}, RSVP{}, err
	}
	r.Name, r.Wish, r.HostNote = strings.TrimSpace(r.Name), strings.TrimSpace(r.Wish), strings.TrimSpace(r.HostNote)
	id, err := randomID(12)
	if err != nil {
		return Site{}, RSVP{}, err
	}
	r.ID, r.CreatedAt = id, s.now().UTC()
	next := cloneDisk(s.disk)
	key := normalizedRSVPName(r.Name)
	for j := range next.RSVPs[slug] {
		// A Token match (meetup.html's localStorage id) identifies the same
		// guest even if they also edited their typed name; without a token
		// (every other Kind, or a guest with storage disabled) the name match
		// below is the only signal, exactly as before this field existed.
		sameGuest := r.Token != "" && next.RSVPs[slug][j].Token == r.Token
		sameGuest = sameGuest || (r.Token == "" && normalizedRSVPName(next.RSVPs[slug][j].Name) == key)
		if sameGuest {
			// The stable ID and original timestamp make a repeated form submit an
			// update, not a second guest.
			r.ID, r.CreatedAt = next.RSVPs[slug][j].ID, next.RSVPs[slug][j].CreatedAt
			next.RSVPs[slug][j] = r
			if err := s.saveLocked(next); err != nil {
				return Site{}, RSVP{}, err
			}
			s.disk = next
			return cloneSite(next.Sites[i]), r, nil
		}
	}
	if len(next.RSVPs[slug]) >= 500 {
		return Site{}, RSVP{}, ErrRSVPFull
	}
	next.RSVPs[slug] = append(next.RSVPs[slug], r)
	if err := s.saveLocked(next); err != nil {
		return Site{}, RSVP{}, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), r, nil
}

// MarkRSVPFullNotified returns true exactly once per site, even over a
// restart. It is intentionally separate from AddRSVP: a failed notification
// should not roll back the successful earlier replies.
func (s *Store) MarkRSVPFullNotified(slug string) (Site, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published {
		return Site{}, false, ErrNotFound
	}
	if s.disk.Sites[i].RSVPCapNotified {
		return cloneSite(s.disk.Sites[i]), false, nil
	}
	next := cloneDisk(s.disk)
	next.Sites[i].RSVPCapNotified = true
	if err := s.saveLocked(next); err != nil {
		return Site{}, false, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), true, nil
}

func validateRSVP(r RSVP, content templates.SiteContent) error {
	if strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 80 {
		return errors.New("RSVP name must be 1–80 characters")
	}
	if utf8.RuneCountInString(r.Wish) > 600 {
		return errors.New("RSVP wish must be at most 600 characters")
	}
	if content.Kind == templates.Meetup {
		return validateMeetupRSVP(r, content)
	}
	if r.Answer != "yes" && r.Answer != "maybe" && r.Answer != "no" {
		return errors.New("RSVP answer must be yes, maybe or no")
	}
	if r.Guests < 1 || r.Guests > 20 {
		return errors.New("RSVP guests must be 1–20")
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

func (s *Store) ActiveCount(owner string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, site := range s.disk.Sites {
		if site.Owner == owner && site.Published {
			count++
		}
	}
	return count
}

func (s *Store) HasPhoto(slug, photoID string) (Site, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.bySlugLocked(slug)
	if i < 0 || !s.disk.Sites[i].Published || !isPhotoID(photoID) {
		return Site{}, false
	}
	for _, photo := range s.disk.Sites[i].Content.Photos {
		if photo.URL == photoID {
			return cloneSite(s.disk.Sites[i]), true
		}
	}
	return Site{}, false
}

func (s *Store) WritePhoto(siteID, photoID string, data []byte) error {
	if !isPhotoID(photoID) || siteID == "" {
		return errors.New("invalid photo id")
	}
	dir := filepath.Join(s.mediaDir, siteID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, photoID+".jpg"), data, 0o600)
}

func (s *Store) ReadPhoto(site Site, photoID string) ([]byte, error) {
	if !isPhotoID(photoID) {
		return nil, ErrNotFound
	}
	return os.ReadFile(filepath.Join(s.mediaDir, site.ID, photoID+".jpg"))
}

func (s *Store) bySlugLocked(slug string) int {
	for i := range s.disk.Sites {
		if s.disk.Sites[i].Slug == slug {
			return i
		}
	}
	return -1
}

func normalizedRSVPName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// RecoveredCorrupt reports whether Open isolated a broken sites.json. App
// uses it to notify configured operators after a router is available.
func (s *Store) RecoveredCorrupt() bool { return s.corrupt }

func randomID(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("sites: random id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
