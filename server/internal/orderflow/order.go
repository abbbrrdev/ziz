// Package orderflow keeps an order Ziz finishes on its own when a site can't
// take it (login, CAPTCHA, payment, no online ordering): pick a branch of the
// chain, one confirmation card, a WhatsApp chat with the venue, the venue's
// questions/prepayment/confirmation routed back to the chat the order came
// from, and a status on request. Money never goes through Ziz.
//
// State lives in data/orders.json, AES-256-GCM encrypted with its own
// context; nothing here talks to a messenger — internal/app does that.
package orderflow

import (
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

type Status string

const (
	ChoosingBranch  Status = "choosing_branch"  // the branch list is in the chat
	NeedTime        Status = "need_time"        // the chosen branch is closed at that time
	AwaitingConfirm Status = "awaiting_confirm" // the card «отправить?» waits for the author
	Sent            Status = "sent"             // written to the venue, waiting for an answer
	Question        Status = "question"         // the venue asked something; waiting for the author
	Prepayment      Status = "prepayment"       // the venue wants a prepayment; the author pays themselves
	Confirmed       Status = "confirmed"
	Declined        Status = "declined"
	Silent          Status = "silent" // reminded once, still silent: the chat was offered a call / another branch
	Cancelled       Status = "cancelled"

	ChannelWhatsApp = "whatsapp"
	ChannelCall     = "call"

	storeContext = "orders"
	maxOpenAge   = 3 * 24 * time.Hour // an unfinished order older than this is dropped
	keepClosed   = 7 * 24 * time.Hour
)

// Branch is one point of the chain from the places directory.
type Branch struct {
	Name     string `json:"name"`
	Address  string `json:"address,omitempty"`
	Phone    string `json:"phone,omitempty"`    // +7…, WhatsApp when the place lists it, else the first phone
	WhatsApp bool   `json:"whatsapp,omitempty"` // Phone is a WhatsApp number
	Hours    string `json:"hours,omitempty"`    // as the directory gives it
	URL      string `json:"url,omitempty"`

	Landmark string  `json:"landmark,omitempty"` // «ТРЦ Хан Шатыр»
	District string  `json:"district,omitempty"` // «район Есиль»
	Lat      float64 `json:"lat,omitempty"`
	Lon      float64 `json:"lon,omitempty"`
	// DistKm is the distance from the location the author shared for this
	// order (the coordinates themselves are never stored); 0 = unknown.
	DistKm float64 `json:"dist_km,omitempty"`
}

// Label is «Сарайшык 5» — the address; else the mall it is in, the
// district, or the name when nothing else is known.
func (b Branch) Label() string {
	for _, s := range []string{b.Address, b.Landmark, b.District} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return strings.TrimSpace(b.Name)
}

type Order struct {
	ID         string `json:"id"`
	Chat       string `json:"chat"`                  // where the order was asked: a group (tgg:/wag:/img:) or a personal handle
	Author     string `json:"author"`                // personal handle of the person who asked; the only one who confirms
	AuthorName string `json:"author_name,omitempty"` // for «Рауан, что ответить?» in a group
	Channel    string `json:"channel,omitempty"`     // group channel name (telegram/whatsapp) for a group order
	GroupTitle string `json:"group_title,omitempty"`

	Business string   `json:"business"` // «Тәп-Тәтті»
	Aliases  []string `json:"aliases,omitempty"`
	City     string   `json:"city,omitempty"`

	Item        string `json:"item,omitempty"`
	Quantity    string `json:"quantity,omitempty"`
	Date        string `json:"date,omitempty"` // YYYY-MM-DD
	Time        string `json:"time,omitempty"` // HH:MM
	Fulfillment string `json:"fulfillment,omitempty"`
	Name        string `json:"name,omitempty"`
	Notes       string `json:"notes,omitempty"`

	Branches []Branch `json:"branches,omitempty"`
	Page     int      `json:"page,omitempty"`     // which ListMax-long page of the branch list is shown
	District string   `json:"district,omitempty"` // the branch list is limited to this district
	Branch   *Branch  `json:"branch,omitempty"`
	Via      string   `json:"via,omitempty"` // ChannelWhatsApp | ChannelCall
	ThreadID string   `json:"thread_id,omitempty"`

	Status         Status    `json:"status"`
	Question       string    `json:"question,omitempty"`        // the venue's open question
	AskedPrivately bool      `json:"asked_privately,omitempty"` // the question needs personal data and went to the author's DM
	Prepayment     string    `json:"prepayment,omitempty"`      // the venue's words about the prepayment, as sent
	Amount         string    `json:"amount,omitempty"`          // «5 000 ₸» when readable
	LastBusiness   string    `json:"last_business,omitempty"`
	LastBusinessAt time.Time `json:"last_business_at,omitempty"`
	FirstSentAt    time.Time `json:"first_sent_at,omitempty"`
	LastZizAt      time.Time `json:"last_ziz_at,omitempty"`
	ZizCount       int       `json:"ziz_count,omitempty"`
	Reminded       bool      `json:"reminded,omitempty"`
	Summary        string    `json:"summary,omitempty"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
}

// InGroup reports whether the order was asked in a group chat.
func (o Order) InGroup() bool {
	return strings.HasPrefix(o.Chat, "tgg:") || strings.HasPrefix(o.Chat, "wag:") || strings.HasPrefix(o.Chat, "img:")
}

// Open reports whether the order still needs something (not finished).
func (o Order) Open() bool {
	switch o.Status {
	case Confirmed, Declined, Cancelled:
		return false
	}
	return true
}

// WaitsForAuthor reports whether the author's next message in the chat is
// the answer Ziz is waiting for.
func (o Order) WaitsForAuthor() bool {
	return o.Status == Question || o.Status == Prepayment || o.Status == NeedTime
}

// WaitsForVenue reports whether Ziz wrote last and the venue owes an answer.
func (o Order) WaitsForVenue() bool {
	return (o.Status == Sent || o.Status == Silent) && o.ThreadID != ""
}

// Store keeps orders encrypted on disk.
type Store struct {
	mu     sync.Mutex
	path   string
	key    []byte
	orders []*Order
	now    func() time.Time
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, storeContext); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "orders.json"), key: append([]byte(nil), key...), now: time.Now}
	if err := crypt.LoadJSON(s.path, s.key, storeContext, &s.orders); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// SetClock replaces time.Now (tests).
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// Create stores a new order and returns it with an id.
func (s *Store) Create(o Order) (Order, error) {
	if strings.TrimSpace(o.Chat) == "" || strings.TrimSpace(o.Author) == "" || strings.TrimSpace(o.Business) == "" {
		return Order{}, errors.New("order needs chat, author and business")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	now := s.now()
	o.ID, o.Created, o.Updated = newID(), now, now
	if o.Status == "" {
		o.Status = ChoosingBranch
	}
	// A new order for the same chain in the same chat replaces the unfinished one.
	for _, old := range s.orders {
		if old.Chat == o.Chat && old.Open() && old.ThreadID == "" && sameText(old.Business, o.Business) {
			old.Status, old.Updated = Cancelled, now
		}
	}
	c := o
	s.orders = append(s.orders, &c)
	return c, s.save()
}

// Update applies fn to the order with id and saves it.
func (s *Store) Update(id string, fn func(*Order) error) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.find(func(o *Order) bool { return o.ID == id })
	if o == nil {
		return Order{}, fmt.Errorf("заказ %s не найден", id)
	}
	backup := *o
	if err := fn(o); err != nil {
		*o = backup
		return Order{}, err
	}
	o.Updated = s.now()
	return *o, s.save()
}

func (s *Store) Get(id string) (Order, bool) {
	return s.one(func(o *Order) bool { return o.ID == id })
}

// ByThread finds the order whose venue chat is threadID.
func (s *Store) ByThread(threadID string) (Order, bool) {
	if threadID == "" {
		return Order{}, false
	}
	return s.one(func(o *Order) bool { return o.ThreadID == threadID })
}

// Active lists the chat's orders worth a status: open ones and those
// confirmed or declined within the last two days, newest first.
func (s *Store) Active(chat string) []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	now := s.now()
	var out []Order
	for i := len(s.orders) - 1; i >= 0; i-- {
		o := s.orders[i]
		if o.Chat != chat || o.Status == Cancelled {
			continue
		}
		if o.Open() || now.Sub(o.Updated) < 48*time.Hour {
			out = append(out, *o)
		}
	}
	return out
}

// WaitingAuthor is the newest order in chat waiting for author's answer.
func (s *Store) WaitingAuthor(chat, author string) (Order, bool) {
	return s.one(func(o *Order) bool {
		return o.Chat == chat && o.Author == author && o.WaitsForAuthor() && !o.AskedPrivately
	})
}

// Choosing is the author's newest order in chat still waiting for a branch.
func (s *Store) Choosing(chat, author string) (Order, bool) {
	return s.one(func(o *Order) bool { return o.Chat == chat && o.Author == author && o.Status == ChoosingBranch })
}

// WaitingPrivately is the newest order whose question went to author's DM.
func (s *Store) WaitingPrivately(author string) (Order, bool) {
	return s.one(func(o *Order) bool { return o.Author == author && o.Status == Question && o.AskedPrivately })
}

// AwaitingConfirm is the newest order in chat whose send card waits for author.
func (s *Store) AwaitingConfirm(chat, author string) (Order, bool) {
	return s.one(func(o *Order) bool { return o.Chat == chat && o.Author == author && o.Status == AwaitingConfirm })
}

// WaitingVenue lists every order whose venue owes an answer.
func (s *Store) WaitingVenue() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	var out []Order
	for _, o := range s.orders {
		if o.WaitsForVenue() {
			out = append(out, *o)
		}
	}
	return out
}

func (s *Store) one(match func(*Order) bool) (Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	if o := s.find(match); o != nil {
		return *o, true
	}
	return Order{}, false
}

func (s *Store) find(match func(*Order) bool) *Order {
	for i := len(s.orders) - 1; i >= 0; i-- {
		if match(s.orders[i]) {
			return s.orders[i]
		}
	}
	return nil
}

func (s *Store) expire() {
	now := s.now()
	for _, o := range s.orders {
		if o.Open() && now.Sub(o.Created) > maxOpenAge {
			o.Status, o.Updated = Cancelled, now
		}
	}
	s.orders = slices.DeleteFunc(s.orders, func(o *Order) bool { return !o.Open() && now.Sub(o.Updated) > keepClosed })
}

func (s *Store) save() error { return crypt.SaveJSON(s.path, s.key, storeContext, s.orders) }

func newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "o" + hex.EncodeToString(b)
}

func sameText(a, b string) bool { return ChainKey(a) == ChainKey(b) }
