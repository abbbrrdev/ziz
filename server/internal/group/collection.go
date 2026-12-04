package group

import (
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
)

// ErrCollectionRecipient: the recipient tried to mark themselves as a payer.
var ErrCollectionRecipient = errors.New("получатель не скидывает сам себе")

// ErrAlreadyMarked: the participant has already declared a contribution;
// MarkCollection returns the collection alongside it.
var ErrAlreadyMarked = errors.New("участник уже отмечен")

// Collection tracks declared contributions only; it never moves or verifies money.
type Collection struct {
	ID              string                  `json:"id"`
	GroupID         string                  `json:"group_id"`
	RecipientName   string                  `json:"recipient_name,omitempty"`
	RecipientID     string                  `json:"recipient_id"`
	Amount          float64                 `json:"amount"`
	CreatorID       string                  `json:"creator_id"`
	Title           string                  `json:"title"`
	MembersComplete bool                    `json:"members_complete"`
	Participants    []CollectionParticipant `json:"participants"`
	ReminderCount   int                     `json:"reminder_count,omitempty"`
	LastReminderAt  time.Time               `json:"last_reminder_at,omitempty"`
	Reminders       bool                    `json:"reminders"`
	Closed          bool                    `json:"closed"`
	Created         time.Time               `json:"created"`
}
type CollectionParticipant struct {
	Name         string    `json:"name"`
	AuthorID     string    `json:"author_id,omitempty"`
	Paid         bool      `json:"paid"`
	LastReminder time.Time `json:"last_reminder,omitempty"`
}

func (s *Store) CreateCollection(groupID, creator, recipient, recipientName, title string, amount float64, names []string, reminders bool, now time.Time) (Collection, error) {
	title = strings.TrimSpace(title)
	if containsPaymentData(title) || (recipient == "" && strings.TrimSpace(recipientName) == "") || containsPaymentData(recipientName) || amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) || groupID == "" || creator == "" || title == "" || len(names) > 100 {
		return Collection{}, errors.New("нужны название сбора и список участников")
	}
	c := Collection{ID: newID(), GroupID: groupID, CreatorID: creator, RecipientID: recipient, RecipientName: strings.TrimSpace(recipientName), Amount: amount, Title: title, Reminders: reminders, Created: now}
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if name == "" || seen[key] || containsPaymentData(name) {
			return Collection{}, errors.New("имена участников должны быть непустыми и различаться")
		}
		seen[key] = true
		c.Participants = append(c.Participants, CollectionParticipant{Name: name})
	}
	excludeRecipient(&c)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disk.Collections = append(s.disk.Collections, c)
	if err := s.saveLocked(); err != nil {
		s.disk.Collections = s.disk.Collections[:len(s.disk.Collections)-1]
		return Collection{}, err
	}
	return cloneCollection(c), nil
}
func cloneCollection(c Collection) Collection {
	c.Participants = append([]CollectionParticipant(nil), c.Participants...)
	return c
}
func (s *Store) Collection(groupID, id string) (Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Collections) - 1; i >= 0; i-- {
		c := s.disk.Collections[i]
		if c.GroupID == groupID && ((id != "" && c.ID == id) || (id == "" && !c.Closed)) {
			return cloneCollection(c), nil
		}
	}
	return Collection{}, errors.New("сбор не найден")
}
func (s *Store) MarkCollection(groupID, id string, author Author, target string) (Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if c.Closed {
			return Collection{}, errors.New("сбор закрыт")
		}
		if author.ID == "" {
			return Collection{}, errors.New("автор неизвестен")
		}
		if target == "" && c.RecipientID != "" && author.ID == c.RecipientID {
			return Collection{}, ErrCollectionRecipient
		}
		self := target == ""
		if self {
			target = author.Name
		} else {
			return Collection{}, errors.New("для отметки другого нужен проверенный ID участника")
		}
		target = strings.TrimSpace(target)
		if !self && target == "" {
			return Collection{}, errors.New("автор неизвестен")
		}
		if self {
			for j := range c.Participants {
				if c.Participants[j].AuthorID == author.ID {
					if c.Participants[j].Paid {
						return cloneCollection(*c), ErrAlreadyMarked
					}
					old := c.Participants[j]
					c.Participants[j].Paid = true
					if isPlaceholderName(old.Name) && !isPlaceholderName(author.Name) {
						c.Participants[j].Name = strings.TrimSpace(author.Name)
					}
					if err := s.saveLocked(); err != nil {
						c.Participants[j] = old
						return Collection{}, err
					}
					return cloneCollection(*c), nil
				}
			}
		}
		for j := range c.Participants {
			if (self && c.Participants[j].AuthorID == author.ID) || (strings.EqualFold(c.Participants[j].Name, target) && target != "") {
				if self && c.Participants[j].AuthorID != "" && c.Participants[j].AuthorID != author.ID {
					return Collection{}, errors.New("имя уже связано с другим участником")
				}
				old := c.Participants[j]
				if self {
					c.Participants[j].AuthorID = author.ID
				}
				c.Participants[j].Paid = true
				if err := s.saveLocked(); err != nil {
					c.Participants[j] = old
					return Collection{}, err
				}
				return cloneCollection(*c), nil
			}
		}
		if self && target == "" && !containsPaymentData(author.ID) {
			target = DisplayName(author)
		}
		if self && target != "" && !containsPaymentData(target) && len(c.Participants) < 100 {
			old := cloneCollection(*c)
			c.Participants = append(c.Participants, CollectionParticipant{Name: target, AuthorID: author.ID, Paid: true})
			if err := s.saveLocked(); err != nil {
				*c = old
				return Collection{}, err
			}
			return cloneCollection(*c), nil
		}
		return Collection{}, errors.New("участник не найден; уточните имя в списке")
	}
	return Collection{}, errors.New("сбор не найден")
}
func (s *Store) CloseCollection(groupID, id, author string) (Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if author == "" || author != c.CreatorID {
			return Collection{}, errors.New("закрыть сбор может только организатор")
		}
		old := c.Closed
		c.Closed = true
		if err := s.saveLocked(); err != nil {
			c.Closed = old
			return Collection{}, err
		}
		return cloneCollection(*c), nil
	}
	return Collection{}, errors.New("сбор не найден")
}

// ReserveCollectionReminders records the limit before exposing names. A failed
// send may consume the quota, but concurrent requests cannot exceed it.
func (s *Store) ReserveCollectionReminders(groupID, id, author string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if c.Closed || !c.Reminders || author == "" || author != c.CreatorID {
			return nil, errors.New("напоминания недоступны")
		}
		old := cloneCollection(*c)
		var names []string
		for j := range c.Participants {
			p := &c.Participants[j]
			if !p.Paid && (p.LastReminder.IsZero() || now.Sub(p.LastReminder) >= 24*time.Hour) {
				names = append(names, p.Name)
				p.LastReminder = now
			}
		}
		if len(names) > 0 {
			if err := s.saveLocked(); err != nil {
				*c = old
				return nil, err
			}
		}
		return names, nil
	}
	return nil, errors.New("сбор не найден")
}

// excludeRecipient removes the person money is sent to from the payers:
// they are never counted in the split or in «кто не скинул».
func excludeRecipient(c *Collection) {
	name := strings.TrimSpace(c.RecipientName)
	kept := c.Participants[:0]
	for _, p := range c.Participants {
		if c.RecipientID != "" && p.AuthorID == c.RecipientID {
			continue
		}
		if p.AuthorID == "" && name != "" && strings.EqualFold(strings.TrimSpace(p.Name), name) {
			continue
		}
		kept = append(kept, p)
	}
	c.Participants = kept
}

// Refuse payment details rather than persisting them.
func containsPaymentData(s string) bool {
	digits := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits++
			if digits >= 12 {
				return true
			}
		}
	}
	return strings.Contains(strings.ToLower(s), "iban") || strings.Contains(strings.ToLower(s), "реквизит")
}
