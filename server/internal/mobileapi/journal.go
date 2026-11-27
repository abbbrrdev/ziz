package mobileapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// JournalMax is how many of the most recent messages are kept per person —
// enough for the app's chat screen to show real history without the file
// growing without bound.
const JournalMax = 500

const journalFileVer = 1

// JournalEntry is one side of an exchange, recorded for the mobile app's
// history regardless of which channel it happened on. Channel is "app" for a
// turn that went through the mobile API, or the originating messenger
// ("telegram", "whatsapp", "imessage") otherwise — see
// docs/tasks/48-mobile-api.md point 3: "Сообщения из приложения помечай
// каналом app".
//
// ID is minted once, at Append time, and reused on every later List — a
// Message's React-Native list key on the mobile app, so it must stay stable
// across polls or the app replays every bubble's entrance animation (see
// app's journalMessages). Rich is the structured form of a reply that would
// otherwise degrade to Text forever (a photo, an invitation link, a choice
// card) — see Capture.Messages/PlainText, which produce both in lockstep.
type JournalEntry struct {
	ID      string       `json:"id,omitempty"`
	Role    string       `json:"role"` // "user" | "assistant"
	Channel string       `json:"channel"`
	Text    string       `json:"text"`
	At      time.Time    `json:"at"`
	Rich    *RichPayload `json:"rich,omitempty"`
}

// RichPayload mirrors the non-text subset of Message: everything Text alone
// can't carry when a journal entry is replayed into a mobile Message again.
type RichPayload struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"` // image caption
	Options []ChoiceOption `json:"options,omitempty"`
	Title   string         `json:"title,omitempty"`
	Host    string         `json:"host,omitempty"`
	URL     string         `json:"url,omitempty"`
	Cover   *Cover         `json:"cover,omitempty"`
	URI     string         `json:"uri,omitempty"`
	Rows    []SeatmapRow   `json:"rows,omitempty"` // seatmap
}

type journalFile struct {
	Version int            `json:"version"`
	Entries []JournalEntry `json:"entries,omitempty"`
}

// Journal is an encrypted, per-person append log — one opaque file per
// handle, the same sharding internal/memory uses, so erasing one person's
// history never touches another's file.
type Journal struct {
	mu  sync.Mutex
	dir string
	key []byte
}

// OpenJournal creates or opens data/mobile/journal/.
func OpenJournal(dataDir string, key []byte) (*Journal, error) {
	if len(key) != 32 {
		return nil, errors.New("mobileapi: ZIZ_SECRET_KEY is required")
	}
	dir := filepath.Join(dataDir, "mobile", "journal")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Journal{dir: dir, key: key}, nil
}

func (j *Journal) pathFor(handle string) string {
	sum := sha256.Sum256([]byte(handle))
	return filepath.Join(j.dir, hex.EncodeToString(sum[:])+".json.enc")
}

func (j *Journal) readLocked(handle string) (journalFile, error) {
	b, err := os.ReadFile(j.pathFor(handle))
	if errors.Is(err, os.ErrNotExist) {
		return journalFile{}, nil
	}
	if err != nil {
		return journalFile{}, err
	}
	var wrapped encryptedFile
	if err := json.Unmarshal(b, &wrapped); err != nil {
		return journalFile{}, fmt.Errorf("mobileapi: parse journal: %w", err)
	}
	plain, err := crypt.DecryptContext(j.key, "mobile-journal", wrapped.Ciphertext)
	if err != nil {
		return journalFile{}, fmt.Errorf("mobileapi: decrypt journal: %w", err)
	}
	var f journalFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return journalFile{}, fmt.Errorf("mobileapi: parse decrypted journal: %w", err)
	}
	return f, nil
}

func (j *Journal) writeLocked(handle string, f journalFile) error {
	f.Version = journalFileVer
	plain, err := json.Marshal(f)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.EncryptContext(j.key, "mobile-journal", plain)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(encryptedFile{Version: journalFileVer, Ciphertext: ciphertext}, "", "  ")
	if err != nil {
		return err
	}
	path := j.pathFor(handle)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Append adds entries (in order) to handle's journal, trimming to the most
// recent JournalMax.
func (j *Journal) Append(handle string, entries ...JournalEntry) error {
	if len(entries) == 0 {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := j.readLocked(handle)
	if err != nil {
		return err
	}
	f.Entries = append(f.Entries, entries...)
	if n := len(f.Entries); n > JournalMax {
		f.Entries = append([]JournalEntry{}, f.Entries[n-JournalMax:]...)
	}
	return j.writeLocked(handle, f)
}

// List returns handle's journal, oldest first.
func (j *Journal) List(handle string) ([]JournalEntry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := j.readLocked(handle)
	if err != nil {
		return nil, err
	}
	return f.Entries, nil
}

// Clear replaces handle's journal with an empty one — "очистить переписку"
// in the app. Unlike DeleteOwner (full erasure, task 41 "мои данные"), the
// file still exists afterwards: mobileZizChat tells an intentionally empty
// journal apart from one that has never existed (pre-journal legacy users)
// by file presence, not entry count, so clearing doesn't resurrect the old
// cross-channel history as the chat list's preview.
func (j *Journal) Clear(handle string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.writeLocked(handle, journalFile{})
}

// Exists reports whether handle has a journal file at all, regardless of
// how many entries are in it.
func (j *Journal) Exists(handle string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	_, err := os.Stat(j.pathFor(handle))
	return err == nil
}

// DeleteOwner removes handle's journal file entirely.
func (j *Journal) DeleteOwner(handle string) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	err := os.Remove(j.pathFor(handle))
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return 1, nil
}
