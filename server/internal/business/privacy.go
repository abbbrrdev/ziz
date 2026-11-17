package business

import "slices"

// OwnerExport is deliberately limited to one Business connection owner.
// It includes their own Business data but never tokens (there are none in
// this store) or another connection owner's drafts/messages.
type OwnerExport struct {
	Connections []Connection `json:"connections"`
	Messages    []Message    `json:"messages"`
	Drafts      []Draft      `json:"drafts"`
}

func (s *Store) ExportOwner(ownerID int64) OwnerExport {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := map[string]bool{}
	out := OwnerExport{}
	for _, c := range s.disk.Connections {
		if c.UserID == ownerID {
			out.Connections = append(out.Connections, c)
			ids[c.ID] = true
		}
	}
	for _, m := range s.disk.Messages {
		if ids[m.ConnectionID] {
			out.Messages = append(out.Messages, m)
		}
	}
	for _, d := range s.disk.Drafts {
		if d.OwnerID == ownerID {
			out.Drafts = append(out.Drafts, d)
		}
	}
	return out
}

// RemoveOwner disconnects Telegram Business locally and drops every row that
// can identify the owner. Telegram sends connection updates; without this
// local connection Ziz can no longer process that owner's Business traffic.
func (s *Store) RemoveOwner(ownerID int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := map[string]bool{}
	for _, c := range s.disk.Connections {
		if c.UserID == ownerID {
			ids[c.ID] = true
		}
	}
	n := 0
	before := len(s.disk.Connections)
	s.disk.Connections = slices.DeleteFunc(s.disk.Connections, func(c Connection) bool { return ids[c.ID] })
	n += before - len(s.disk.Connections)
	before = len(s.disk.Messages)
	s.disk.Messages = slices.DeleteFunc(s.disk.Messages, func(m Message) bool { return ids[m.ConnectionID] })
	n += before - len(s.disk.Messages)
	before = len(s.disk.Drafts)
	s.disk.Drafts = slices.DeleteFunc(s.disk.Drafts, func(d Draft) bool { return d.OwnerID == ownerID })
	n += before - len(s.disk.Drafts)
	before = len(s.disk.Exclusions)
	s.disk.Exclusions = slices.DeleteFunc(s.disk.Exclusions, func(x exclusion) bool { return x.OwnerID == ownerID })
	n += before - len(s.disk.Exclusions)
	before = len(s.disk.Away)
	s.disk.Away = slices.DeleteFunc(s.disk.Away, func(x away) bool { return x.OwnerID == ownerID })
	n += before - len(s.disk.Away)
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
