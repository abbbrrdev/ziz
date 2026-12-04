// Package group contains the channel-neutral representation and durable state
// of a Ziz group conversation.  It deliberately knows nothing about a
// messenger SDK or the agent, so every channel can use the same privacy and
// poll rules.
package group

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// Author identifies the individual who wrote a group message. ID is always
// their private-channel handle (tg:…, wa:…, phone number or email), not a
// display name.
type Author struct {
	ID, Name string
}

// Message is the normalized form received from any group-capable channel.
// GroupID is the durable group handle (tgg:, wag: or img:).
type Message struct {
	Channel, GroupID string
	// GroupTitle is the chat's display name when the channel knows it; used
	// to make a message moved to a private chat self-contained.
	GroupTitle       string
	Author           Author
	ReplyAuthor      Author
	MentionedAuthors []Author
	Members          []Author
	MembersComplete  bool
	Text             string
	// At is the channel-provided creation time when it is available. History
	// uses it for its strict retention window; it is never persisted by Store.
	At             time.Time
	AddressedToZiz bool
	ReplyToZiz     bool
	QuotedText     string
	// ReplyTo is a channel-native message reference. It is opaque to the core
	// and is passed back to GroupChannel.Reply unchanged.
	ReplyTo string
	// Image is a short-lived in-memory attachment. These fields must never be
	// copied into Store; ordinary group media remains private.
	Image     []byte `json:"-"`
	ImageMIME string `json:"-"`
}

// Capabilities says which optional group functions a messenger offers.
type Capabilities struct {
	NativePolls bool
	Mentions    bool
	Replies     bool
}

// Channel is the small adapter every messenger supplies to the group core.
// Direct messages must be sent to Author.ID, never to a display name.
type Channel interface {
	Reply(context.Context, Message, string, string) error
	DirectMessage(context.Context, Author, string) error
	CreatePoll(context.Context, Message, string, []string, bool) (string, error)
	ClosePoll(context.Context, Message, string) error
	Leave(context.Context, Message) error
	Capabilities() Capabilities
}

// Poll is persisted separately from normal chat history. For text polls,
// Votes keeps only the last selection per author. Native channels may use
// NativeID to map provider callbacks to this poll.
type Poll struct {
	ID       string           `json:"id"`
	GroupID  string           `json:"group_id"`
	Channel  string           `json:"channel"`
	NativeID string           `json:"native_id,omitempty"`
	Question string           `json:"question"`
	Options  []string         `json:"options"`
	Multiple bool             `json:"multiple,omitempty"`
	Votes    map[string][]int `json:"votes,omitempty"`
	Closed   bool             `json:"closed,omitempty"`
	Created  time.Time        `json:"created"`
	ClosedAt time.Time        `json:"closed_at,omitempty"`
}

// Result is safe to show in a chat: it contains totals but no voter ids.
type Result struct {
	PollID, Question string
	Options          []string
	Votes            []int
	Voters           int
}

type disk struct {
	KnownMembers map[string]map[string]Author `json:"known_members,omitempty"`
	Polls        []Poll                       `json:"polls"`
	Bills        []Bill                       `json:"bills,omitempty"`
	Collections  []Collection                 `json:"collections,omitempty"`
	Groups       map[string]GroupState        `json:"groups,omitempty"`
}

// GroupState contains operational counters only; it never contains message
// content or member lists.
type GroupState struct {
	ReplyDate  string `json:"reply_date,omitempty"`
	ReplyCount int    `json:"reply_count,omitempty"`
	TestWarned bool   `json:"test_warned,omitempty"`
}

// Store writes data/groups.json atomically. It intentionally stores neither
// ordinary group messages nor personal profiles.
type Store struct {
	mu   sync.Mutex
	path string
	key  []byte
	disk disk
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "groups.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "groups.json"), key: append([]byte(nil), key...)}
	backupDir := crypt.PreEncryptBackupDir(dir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "group", backupDir, &s.disk); err != nil {
		return nil, fmt.Errorf("groups.json: %w", err)
	}
	if s.disk.Groups == nil {
		s.disk.Groups = map[string]GroupState{}
	}
	return s, nil
}

// AllowReply checks the per-group daily cap without incrementing it.
func (s *Store) AllowReply(groupID, date string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.disk.Groups[groupID]
	return state.ReplyDate != date || state.ReplyCount < limit
}

func (s *Store) MarkReply(groupID, date string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.Groups == nil {
		s.disk.Groups = map[string]GroupState{}
	}
	state := s.disk.Groups[groupID]
	if state.ReplyDate != date {
		state.ReplyDate, state.ReplyCount = date, 0
	}
	state.ReplyCount++
	s.disk.Groups[groupID] = state
	return s.saveLocked()
}

// MarkTestWarned makes the one allowed test-mode notice survive a restart.
// It returns false if the group was already warned.
func (s *Store) MarkTestWarned(groupID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.Groups == nil {
		s.disk.Groups = map[string]GroupState{}
	}
	state := s.disk.Groups[groupID]
	if state.TestWarned {
		return false, nil
	}
	state.TestWarned = true
	s.disk.Groups[groupID] = state
	return true, s.saveLocked()
}

func (s *Store) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "group", s.disk)
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("p%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// Create adds a poll. NativeID is optional and may be filled after the
// channel creates its poll; a text poll simply uses its own ID.
func (s *Store) Create(groupID, channel, nativeID, question string, options []string, multiple bool, now time.Time) (Poll, error) {
	question = strings.TrimSpace(question)
	if question == "" || len(options) < 2 || len(options) > 10 {
		return Poll{}, errors.New("опросу нужны вопрос и от 2 до 10 вариантов")
	}
	clean := make([]string, 0, len(options))
	for _, option := range options {
		option = strings.TrimSpace(option)
		if option == "" || slices.Contains(clean, option) {
			return Poll{}, errors.New("варианты опроса должны быть непустыми и разными")
		}
		clean = append(clean, option)
	}
	p := Poll{ID: newID(), GroupID: groupID, Channel: channel, NativeID: nativeID, Question: question, Options: clean, Multiple: multiple, Votes: map[string][]int{}, Created: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disk.Polls = append(s.disk.Polls, p)
	return p, s.saveLocked()
}

func (s *Store) Get(id string) (Poll, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.disk.Polls {
		if p.ID == id {
			return clonePoll(p), true
		}
	}
	return Poll{}, false
}

// FindNative finds an active poll by a provider identifier.
func (s *Store) FindNative(channel, nativeID string) (Poll, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.disk.Polls {
		providerID, _, _ := strings.Cut(p.NativeID, "|")
		if p.Channel == channel && (p.NativeID == nativeID || providerID == nativeID) && !p.Closed {
			return clonePoll(p), true
		}
	}
	return Poll{}, false
}

// Result computes id's current tally without closing it — задача 50 uses
// this to show a live summary while a meetup's poll is still open, unlike
// Close which is a one-way action.
func (s *Store) Result(id string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.disk.Polls {
		if p.ID == id {
			return pollResult(p), nil
		}
	}
	return Result{}, errors.New("опрос не найден")
}

func (s *Store) Active(groupID string) (Poll, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Polls) - 1; i >= 0; i-- {
		p := s.disk.Polls[i]
		if p.GroupID == groupID && !p.Closed {
			return clonePoll(p), true
		}
	}
	return Poll{}, false
}

// Vote replaces one person's previous selection, which is exactly the text
// poll rule. indices are zero-based and must refer to known options.
func (s *Store) Vote(id, author string, indices []int) (Poll, error) {
	if strings.TrimSpace(author) == "" || len(indices) == 0 {
		return Poll{}, errors.New("непонятен голос")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Polls {
		p := &s.disk.Polls[i]
		if p.ID != id {
			continue
		}
		if p.Closed {
			return Poll{}, errors.New("опрос уже закрыт")
		}
		if !p.Multiple && len(indices) != 1 {
			return Poll{}, errors.New("в этом опросе можно выбрать один вариант")
		}
		seen := map[int]bool{}
		for _, n := range indices {
			if n < 0 || n >= len(p.Options) || seen[n] {
				return Poll{}, errors.New("такого варианта нет")
			}
			seen[n] = true
		}
		if p.Votes == nil {
			p.Votes = map[string][]int{}
		}
		p.Votes[author] = slices.Clone(indices)
		if err := s.saveLocked(); err != nil {
			return Poll{}, err
		}
		return clonePoll(*p), nil
	}
	return Poll{}, errors.New("опрос не найден")
}

func (s *Store) Close(id string, now time.Time) (Poll, Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Polls {
		p := &s.disk.Polls[i]
		if p.ID != id {
			continue
		}
		if !p.Closed {
			p.Closed, p.ClosedAt = true, now
			if err := s.saveLocked(); err != nil {
				return Poll{}, Result{}, err
			}
		}
		return clonePoll(*p), pollResult(*p), nil
	}
	return Poll{}, Result{}, errors.New("опрос не найден")
}

func pollResult(p Poll) Result {
	r := Result{PollID: p.ID, Question: p.Question, Options: slices.Clone(p.Options), Votes: make([]int, len(p.Options)), Voters: len(p.Votes)}
	for _, selections := range p.Votes {
		for _, n := range selections {
			if n >= 0 && n < len(r.Votes) {
				r.Votes[n]++
			}
		}
	}
	return r
}

func clonePoll(p Poll) Poll {
	p.Options = slices.Clone(p.Options)
	p.Votes = make(map[string][]int, len(p.Votes))
	for k, v := range p.Votes {
		p.Votes[k] = slices.Clone(v)
	}
	return p
}

// ParseTextVote recognizes either "2" or "Ziz, 2". The returned option is
// zero based. It deliberately accepts no surrounding prose, so ordinary group
// messages cannot accidentally become votes.
func ParseTextVote(text string, optionCount int) (int, bool) {
	text = strings.TrimSpace(strings.ToLower(text))
	for _, prefix := range []string{"ziz,", "ziz:", "зиз,", "зиз:"} {
		text = strings.TrimSpace(strings.TrimPrefix(text, prefix))
	}
	if len(text) != 1 || text[0] < '1' || text[0] > '9' {
		return 0, false
	}
	n := int(text[0] - '1')
	return n, n < optionCount
}
