// Package onboarding persists access admissions, one-time invite codes and
// the waitlist separately from a person's chat history.
package onboarding

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const (
	SourceInvite   = "invite"
	SourceWaitlist = "waitlist"
	SourceOpen     = "open"
	SourceLegacy   = "allowlist"
)

var (
	ErrInvalidCode = errors.New("invalid invite code")
	ErrWaitlistRow = errors.New("waitlist entry not found")
)

// User is an admitted person. PrivacyConsentAt is the time the privacy
// notice was acknowledged (or migrated for a pre-onboarding allowlist user).
type User struct {
	Handle           string    `json:"handle"`
	Source           string    `json:"source"`
	JoinedAt         time.Time `json:"joined_at"`
	WelcomeAt        time.Time `json:"welcome_at,omitempty"`
	PrivacyConsentAt time.Time `json:"privacy_consent_at,omitempty"`
	PrivacyVersion   string    `json:"privacy_version,omitempty"`
	InviteAllowance  int       `json:"invite_allowance,omitempty"`
}

// Invite is a single-use admission code. The raw code is intentionally kept
// only here; usage accounting stores a hash of the newly admitted handle.
type Invite struct {
	Code      string    `json:"code"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by,omitempty"`
	UsedAt    time.Time `json:"used_at,omitempty"`
	UsedBy    string    `json:"used_by,omitempty"`
}

// WaitlistEntry is intentionally small: enough for an operator to admit a
// person, without retaining their chat text.
type WaitlistEntry struct {
	Number     int       `json:"number"`
	Channel    string    `json:"channel"`
	Handle     string    `json:"handle"`
	Name       string    `json:"name,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	From       string    `json:"from"`
	ApprovedAt time.Time `json:"approved_at,omitempty"`
}

type admissionDisk struct {
	Users   map[string]User   `json:"users"`
	Invites map[string]Invite `json:"invites"`
}

type waitlistDisk struct {
	Next    int             `json:"next"`
	Entries []WaitlistEntry `json:"entries"`
}

// Store owns data/onboarding.json and data/waitlist.json. Both writes use
// temp+rename like the other local stores in Ziz.
type Store struct {
	mu       sync.Mutex
	path     string
	waitPath string
	key      []byte
	disk     admissionDisk
	wait     waitlistDisk
	now      func() time.Time
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "onboarding.json and waitlist.json"); err != nil {
		return nil, err
	}
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		path: filepath.Join(dir, "onboarding.json"), waitPath: filepath.Join(dir, "waitlist.json"), now: time.Now, key: append([]byte(nil), key...),
		disk: admissionDisk{Users: map[string]User{}, Invites: map[string]Invite{}},
	}
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "onboarding-admissions", crypt.PreEncryptBackupDir(dir, time.Now()), &s.disk); err != nil {
		return nil, fmt.Errorf("onboarding: %w", err)
	}
	if _, err := crypt.LoadOrMigrateJSON(s.waitPath, s.key, "onboarding-waitlist", crypt.PreEncryptBackupDir(dir, time.Now()), &s.wait); err != nil {
		return nil, fmt.Errorf("waitlist: %w", err)
	}
	if s.disk.Users == nil {
		s.disk.Users = map[string]User{}
	}
	if s.disk.Invites == nil {
		s.disk.Invites = map[string]Invite{}
	}
	if s.wait.Next < 1 {
		s.wait.Next = 1
	}
	return s, nil
}

func (s *Store) User(handle string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.disk.Users[handle]
	return u, ok
}

// FindByPrefix looks up an admitted user whose handle starts with prefix —
// used by the mobile sign-in flow (internal/mobileapi) to match a bare phone
// number against a WhatsApp handle ("wa:<jid>"), whose exact device suffix
// it cannot reconstruct from the number alone.
func (s *Store) FindByPrefix(prefix string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for handle, u := range s.disk.Users {
		if strings.HasPrefix(handle, prefix) {
			return u, true
		}
	}
	return User{}, false
}

// Legacy admits an old explicit allowlist contact without a welcome message.
// It preserves the promise that existing testers are not greeted again.
func (s *Store) Legacy(handle, privacyVersion string, at time.Time) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user, ok := s.disk.Users[handle]; ok {
		return user, nil
	}
	user := User{Handle: handle, Source: SourceLegacy, JoinedAt: at, WelcomeAt: at, PrivacyConsentAt: at, PrivacyVersion: privacyVersion}
	s.disk.Users[handle] = user
	return user, s.saveAdmissionsLocked()
}

// CreateInvites makes independent one-time codes for an operator. Count is
// bounded by the caller, keeping this store agnostic about UI policy.
func (s *Store) CreateInvites(createdBy string, count int, at time.Time) ([]Invite, error) {
	if count < 1 {
		return nil, errors.New("invite count must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Invite, 0, count)
	for len(out) < count {
		code, err := newCode()
		if err != nil {
			return nil, err
		}
		if _, exists := s.disk.Invites[code]; exists {
			continue
		}
		invite := Invite{Code: code, CreatedAt: at, CreatedBy: createdBy}
		s.disk.Invites[code] = invite
		out = append(out, invite)
	}
	if err := s.saveAdmissionsLocked(); err != nil {
		return nil, err
	}
	return out, nil
}

// Redeem admits a new person with a valid unused code. Re-entering a code by
// an already admitted person never spends it.
func (s *Store) Redeem(handle, code string, inviteAllowance int, at time.Time) (User, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user, ok := s.disk.Users[handle]; ok {
		return user, false, nil
	}
	invite, ok := s.disk.Invites[code]
	if !ok || !invite.UsedAt.IsZero() {
		return User{}, false, ErrInvalidCode
	}
	invite.UsedAt, invite.UsedBy = at, handle
	s.disk.Invites[code] = invite
	user := User{Handle: handle, Source: SourceInvite, JoinedAt: at, InviteAllowance: inviteAllowance}
	s.disk.Users[handle] = user
	if err := s.saveAdmissionsLocked(); err != nil {
		return User{}, false, err
	}
	return user, true, nil
}

// AdmitOpen accepts an otherwise unknown person only while today's local cap
// has room. A zero limit deliberately means no new open admissions.
func (s *Store) AdmitOpen(handle string, limit int, loc *time.Location, inviteAllowance int, at time.Time) (User, bool, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if user, ok := s.disk.Users[handle]; ok {
		return user, false, true, nil
	}
	if loc == nil {
		loc = time.Local
	}
	day := at.In(loc).Format(time.DateOnly)
	newToday := 0
	for _, user := range s.disk.Users {
		if user.Source == SourceOpen && user.JoinedAt.In(loc).Format(time.DateOnly) == day {
			newToday++
		}
	}
	if limit <= newToday {
		return User{}, false, false, nil
	}
	user := User{Handle: handle, Source: SourceOpen, JoinedAt: at, InviteAllowance: inviteAllowance}
	s.disk.Users[handle] = user
	if err := s.saveAdmissionsLocked(); err != nil {
		return User{}, false, false, err
	}
	return user, true, true, nil
}

// JoinWaitlist is idempotent per handle, so repeated taps do not create a
// noisy operator queue.
func (s *Store) JoinWaitlist(channel, handle, name, from string, at time.Time) (WaitlistEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range s.wait.Entries {
		if entry.Handle == handle {
			return entry, false, nil
		}
	}
	entry := WaitlistEntry{Number: s.wait.Next, Channel: channel, Handle: handle, Name: name, CreatedAt: at, From: from}
	s.wait.Next++
	s.wait.Entries = append(s.wait.Entries, entry)
	if err := s.saveWaitlistLocked(); err != nil {
		return WaitlistEntry{}, false, err
	}
	return entry, true, nil
}

// PendingWaitlist returns latest entries first; callers may take the last 10.
func (s *Store) PendingWaitlist() []WaitlistEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]WaitlistEntry, 0, len(s.wait.Entries))
	for _, entry := range s.wait.Entries {
		if entry.ApprovedAt.IsZero() {
			out = append(out, entry)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number > out[j].Number })
	return out
}

// Approve atomically records the admission and marks the waitlist row used.
func (s *Store) Approve(number, inviteAllowance int, at time.Time) (User, WaitlistEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.wait.Entries {
		entry := &s.wait.Entries[i]
		if entry.Number != number || !entry.ApprovedAt.IsZero() {
			continue
		}
		user, exists := s.disk.Users[entry.Handle]
		if !exists {
			user = User{Handle: entry.Handle, Source: SourceWaitlist, JoinedAt: at, InviteAllowance: inviteAllowance}
			s.disk.Users[entry.Handle] = user
			if err := s.saveAdmissionsLocked(); err != nil {
				return User{}, WaitlistEntry{}, err
			}
		}
		entry.ApprovedAt = at
		if err := s.saveWaitlistLocked(); err != nil {
			return User{}, WaitlistEntry{}, err
		}
		return user, *entry, nil
	}
	return User{}, WaitlistEntry{}, ErrWaitlistRow
}

// MarkWelcome records the notice before it is sent, preventing duplicate
// greetings after a restart while delivery is in flight.
func (s *Store) MarkWelcome(handle, privacyVersion string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.disk.Users[handle]
	if !ok {
		return errors.New("user is not admitted")
	}
	if user.WelcomeAt.IsZero() {
		user.WelcomeAt = at
	}
	if user.PrivacyVersion == "" {
		user.PrivacyVersion = privacyVersion
	}
	s.disk.Users[handle] = user
	return s.saveAdmissionsLocked()
}

// UpdatePrivacyVersion consumes a policy update notice exactly once.
func (s *Store) UpdatePrivacyVersion(handle, privacyVersion string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.disk.Users[handle]
	if !ok {
		return errors.New("user is not admitted")
	}
	user.PrivacyVersion, user.PrivacyConsentAt = privacyVersion, at
	s.disk.Users[handle] = user
	return s.saveAdmissionsLocked()
}

func (s *Store) RecordConsent(handle, privacyVersion string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.disk.Users[handle]
	if !ok {
		return errors.New("user is not admitted")
	}
	user.PrivacyVersion, user.PrivacyConsentAt = privacyVersion, at
	s.disk.Users[handle] = user
	return s.saveAdmissionsLocked()
}

// DeleteUser removes this person's admission metadata and waitlist entry.
// It is called by the existing «удали мои данные» boundary.
func (s *Store) DeleteUser(handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.disk.Users, handle)
	entries := s.wait.Entries[:0]
	for _, entry := range s.wait.Entries {
		if entry.Handle != handle {
			entries = append(entries, entry)
		}
	}
	s.wait.Entries = entries
	if err := s.saveAdmissionsLocked(); err != nil {
		return err
	}
	return s.saveWaitlistLocked()
}

func (s *Store) saveAdmissionsLocked() error { return crypt.SaveJSON(s.path, s.key, "onboarding-admissions", s.disk) }
func (s *Store) saveWaitlistLocked() error   { return crypt.SaveJSON(s.waitPath, s.key, "onboarding-waitlist", s.wait) }

func newCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "z" + hex.EncodeToString(b), nil
}
