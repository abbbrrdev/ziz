package codeagent

import (
	"slices"
	"strings"
)

func (s *Store) All(owner string) []Row {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Row{}
	for _, row := range s.rows {
		if row.Owner == owner {
			out = append(out, row)
		}
	}
	return out
}

func (s *Store) DeleteAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.rows)
	s.rows = slices.DeleteFunc(s.rows, func(row Row) bool { return row.Owner == owner })
	n := before - len(s.rows)
	for key := range s.warned {
		if strings.HasPrefix(key, owner+"\x00") {
			delete(s.warned, key)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.saveLocked()
}
