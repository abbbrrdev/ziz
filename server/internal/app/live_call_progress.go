package app

import (
	"context"
	"errors"
	"sync"
)

type liveCallStatusSender interface {
	SendStatus(context.Context, int64, string) (int64, error)
	EditStatus(context.Context, int64, int64, string) error
}
type liveCallProgressEntry struct {
	owner             string
	chatID, messageID int64
	sequence          uint64
	closed            bool
}

// Tombstones prevent another send even after an ambiguous send failure.
type liveCallProgress struct {
	mu      sync.Mutex
	sender  liveCallStatusSender
	entries map[string]*liveCallProgressEntry
}

func newLiveCallProgress(sender liveCallStatusSender) *liveCallProgress {
	return &liveCallProgress{sender: sender, entries: make(map[string]*liveCallProgressEntry)}
}
func (p *liveCallProgress) Start(ctx context.Context, callID, owner string, chatID int64, text string) error {
	if callID == "" || owner == "" || chatID == 0 || p.sender == nil {
		return errors.New("live call progress: invalid start")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.entries[callID]; exists {
		return errors.New("live call progress: call already started")
	}
	entry := &liveCallProgressEntry{owner: owner, chatID: chatID}
	p.entries[callID] = entry
	id, err := p.sender.SendStatus(ctx, chatID, text)
	if err != nil {
		entry.closed = true
		return err
	}
	if id <= 0 {
		entry.closed = true
		return errors.New("live call progress: invalid message ID")
	}
	entry.messageID = id
	return nil
}

// Sequence numbers start at 1; duplicate and older updates are ignored.
func (p *liveCallProgress) Update(ctx context.Context, callID, owner string, sequence uint64, text string) error {
	return p.edit(ctx, callID, owner, sequence, text, false)
}

// Finish closes the call even if editing fails, preventing late updates.
func (p *liveCallProgress) Finish(ctx context.Context, callID, owner string, sequence uint64, text string) error {
	return p.edit(ctx, callID, owner, sequence, text, true)
}
func (p *liveCallProgress) edit(ctx context.Context, callID, owner string, sequence uint64, text string, finish bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.entries[callID]
	if !ok || owner == "" || entry.owner != owner {
		return errors.New("live call progress: unknown call or owner")
	}
	if entry.closed || (!finish && sequence <= entry.sequence) {
		return nil
	}
	if sequence > entry.sequence {
		entry.sequence = sequence
	}
	entry.closed = finish
	return p.sender.EditStatus(ctx, entry.chatID, entry.messageID, text)
}
