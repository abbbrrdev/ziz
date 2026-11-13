package recipe

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
)

var Categories = []string{"Кино", "Деньги", "Авто", "Семья", "Работа"}

// Catalog returns only recipes that passed moderation. Search intentionally
// covers titles only: an instruction can be more detailed than a public card.
func (s *Store) Catalog(search, category, order string) []Recipe {
	s.mu.Lock()
	defer s.mu.Unlock()
	search = strings.ToLower(strings.TrimSpace(search))
	category = strings.TrimSpace(category)
	var out []Recipe
	for _, r := range s.recipes {
		if !r.Public || r.Status != StatusApproved || (category != "" && r.Category != category) ||
			(search != "" && !strings.Contains(strings.ToLower(r.Title), search)) {
			continue
		}
		out = append(out, clone(r))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if order == "popular" && out[i].Installs != out[j].Installs {
			return out[i].Installs > out[j].Installs
		}
		return out[i].Created.After(out[j].Created)
	})
	return out
}

// PublicByCode returns an approved catalog recipe without its owner or run
// history. Private share links keep using ByCode for their existing behavior.
func (s *Store) PublicByCode(code string) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.recipes {
		if r.Public && r.Status == StatusApproved && strings.EqualFold(r.ShareCode, strings.TrimSpace(code)) {
			return galleryCopy(r), nil
		}
	}
	return Recipe{}, errors.New("recipe not found")
}

// Submit places the author's private recipe into the moderation queue.
func (s *Store) Submit(owner, id, category, authorDisplay string) (Recipe, error) {
	if !validCategory(category) {
		return Recipe{}, errors.New("unknown recipe category")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.recipes {
		r := &s.recipes[i]
		if r.ID != id || r.Owner != owner {
			continue
		}
		r.Category = category
		r.AuthorDisplay = displayName(authorDisplay)
		r.Status = StatusPending
		r.Public = false
		if r.ShareCode == "" {
			r.ShareCode = newShareCode()
		}
		return clone(*r), s.saveLocked()
	}
	return Recipe{}, errors.New("recipe not found")
}

// Moderate is for the trusted operator group. An approved recipe becomes
// public; a rejected or withdrawn recipe never appears in the catalog.
func (s *Store) Moderate(id string, approve bool) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.recipes {
		r := &s.recipes[i]
		if r.ID != id {
			continue
		}
		if r.Status != StatusPending {
			return Recipe{}, fmt.Errorf("recipe is %s", r.Status)
		}
		if approve {
			r.Status, r.Public = StatusApproved, true
		} else {
			r.Status, r.Public = StatusRejected, false
		}
		return clone(*r), s.saveLocked()
	}
	return Recipe{}, errors.New("recipe not found")
}

// Unpublish lets an author remove a recipe from the public catalog.
func (s *Store) Unpublish(owner, id string) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.recipes {
		r := &s.recipes[i]
		if r.ID != id || r.Owner != owner {
			continue
		}
		r.Public, r.Status = false, StatusRejected
		return clone(*r), s.saveLocked()
	}
	return Recipe{}, errors.New("recipe not found")
}

// Import copies a template for its new owner. Approved catalog recipes become
// active after the person's explicit confirmation; ordinary share links keep
// the old safe default of an inactive copy. The install count is atomic with
// the copy creation, so a failed import never inflates it.
func (s *Store) Import(owner, code string) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(owner) == "" {
		return Recipe{}, errors.New("recipe owner is required")
	}
	n := 0
	for _, r := range s.recipes {
		if r.Owner == owner {
			n++
		}
	}
	if n >= s.max {
		return Recipe{}, fmt.Errorf("recipe limit reached (%d)", s.max)
	}
	for i := range s.recipes {
		src := &s.recipes[i]
		if !strings.EqualFold(src.ShareCode, strings.TrimSpace(code)) {
			continue
		}
		isPublic := src.Public && src.Status == StatusApproved
		copy := clone(*src)
		copy.ID, copy.Owner, copy.ShareCode = recipeID("r_"), owner, ""
		copy.Enabled = isPublic
		copy.LastRun, copy.Runs, copy.Fails = time.Time{}, 0, 0
		copy.Public, copy.Category, copy.Installs, copy.AuthorDisplay, copy.Status = false, "", 0, "", ""
		copy.Created = time.Now()
		if isPublic {
			src.Installs++
		}
		s.recipes = append(s.recipes, copy)
		return clone(copy), s.saveLocked()
	}
	return Recipe{}, errors.New("recipe not found")
}

func galleryCopy(r Recipe) Recipe {
	r = clone(r)
	r.Owner, r.ID, r.LastRun, r.Runs, r.Fails = "", "", time.Time{}, 0, 0
	return r
}

func validCategory(category string) bool {
	return slices.Contains(Categories, strings.TrimSpace(category))
}

func displayName(raw string) string {
	if raw = strings.TrimSpace(raw); raw != "" {
		return raw
	}
	return "аноним"
}

func newShareCode() string { return "ZIZ-" + strings.ToUpper(recipeID(""))[:8] }
