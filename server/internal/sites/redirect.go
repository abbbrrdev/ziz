package sites

// SetRedirect sets or clears (empty url) a site's RedirectURL — a one-off
// hook for a single promo-video recording (2026-11-20), not reachable from
// any tool or chat flow. Delete this file and Site.RedirectURL (store.go)
// once that recording is done.
func (s *Store) SetRedirect(owner, slug, url string) (Site, error) {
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
	next.Sites[i].RedirectURL, next.Sites[i].UpdatedAt = url, s.now().UTC()
	if err := s.saveLocked(next); err != nil {
		return Site{}, err
	}
	s.disk = next
	return cloneSite(next.Sites[i]), nil
}
