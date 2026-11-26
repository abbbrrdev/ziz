package sites

import (
	"errors"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/sites/templates"
)

// This file holds the Kind Meetup additions for задача 50 ("собрать друзей
// на настолки"): a guest checks off which evening options work and may
// offer to host, instead of the usual single yes/maybe/no RSVP. It reuses
// Store/Service/Handler as-is — see store.go's validateRSVP/AddRSVP and
// http.go's submit, which branch into validateMeetupRSVP/submitMeetup below.

// SetExpiry makes the public page 404 (same as an unknown slug — see
// GetPublished) once t passes, without deleting the site or its RSVPs. Used
// for meetup pages, whose link must stop working at "the latest evening
// option's date + 24h" per задача 50's requirement; the other six Kinds
// never call this and so never expire.
func (s *Store) SetExpiry(owner, slug string, t time.Time) (Site, error) {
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
	next.Sites[i].ExpiresAt, next.Sites[i].UpdatedAt = t.UTC(), s.now().UTC()
	if err := s.saveLocked(next); err != nil {
		return Site{}, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), nil
}

// linkPattern flags an RSVP comment that tries to smuggle a link — задача
// 50's guests have no account and no moderation, so a free-text field could
// otherwise become a spam vector the organizer has to see.
var linkPattern = regexp.MustCompile(`(?i)https?://|www\.|\b[a-z0-9-]+\.(com|ru|kz|net|org|io|me|site|xyz)\b`)

func containsLink(s string) bool { return linkPattern.MatchString(s) }

func validateMeetupRSVP(r RSVP, content templates.SiteContent) error {
	if len(r.Options) == 0 {
		return errors.New("отметьте хотя бы один подходящий вечер")
	}
	if len(r.Options) > len(content.Program) {
		return errors.New("слишком много вариантов")
	}
	seen := map[string]bool{}
	for _, id := range r.Options {
		if !hasProgramID(content.Program, id) || seen[id] {
			return errors.New("неизвестный вариант вечера")
		}
		seen[id] = true
	}
	if utf8.RuneCountInString(r.HostNote) > 300 {
		return errors.New("комментарий о доме должен быть короче 300 символов")
	}
	if containsLink(r.HostNote) || containsLink(r.Wish) {
		return errors.New("без ссылок в комментарии")
	}
	return nil
}

func hasProgramID(items []templates.ProgramItem, id string) bool {
	for _, it := range items {
		if it.ID != "" && it.ID == id {
			return true
		}
	}
	return false
}

// CreateDirect and UpdateDirect build SiteContent in Go instead of asking a
// model to fill it from free text — задача 50's meetup content (the
// organizer's already-structured evening options) comes from an agent tool
// argument, not from prose Qwen would have to interpret. Both still run the
// same normalizeContent as the Filler path, so Style/Theme/Lang defaults and
// field-length clipping stay identical for every Kind.
func (s *Service) CreateDirect(owner string, content templates.SiteContent) (Result, error) {
	if !s.unlimited[owner] && s.store.ActiveCount(owner) >= s.perUser {
		return Result{}, fmt.Errorf("достигнут лимит: не больше %d активных сайтов; скрой старый через site_hide", s.perUser)
	}
	content = normalizeContent(content, content.Kind)
	v, err := s.store.Create(owner, content)
	if err != nil {
		return Result{}, err
	}
	return s.result(v, nil, nil, 0), nil
}

func (s *Service) UpdateDirect(owner, slug string, content templates.SiteContent) (Result, error) {
	previous, err := s.store.Get(owner, slug)
	if err != nil {
		return Result{}, err
	}
	content = normalizeContent(content, previous.Content.Kind)
	v, err := s.store.Update(owner, slug, content)
	if err != nil {
		return Result{}, err
	}
	return s.result(v, nil, nil, 0), nil
}

// SetExpiry is Service's thin pass-through to Store.SetExpiry, mirroring
// SetRedirect right above it.
func (s *Service) SetExpiry(owner, slug string, t time.Time) (Site, error) {
	return s.store.SetExpiry(owner, slug, t)
}

// Get is a thin pass-through to Store.Get: задача 50's app layer needs an
// owner's full Site (not just the public Result) to append an outcome note
// on top of its existing content once the organizer picks a time.
func (s *Service) Get(owner, slug string) (Site, error) {
	return s.store.Get(owner, slug)
}
