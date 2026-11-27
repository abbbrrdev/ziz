// Package outreach lets Ziz talk to businesses on a person's behalf: it opens a
// WhatsApp chat with a restaurant's (barber's, car wash's…) administrator,
// keeps the thread, recognises the administrator's replies and hands them back
// to the person's conversation, and notices when nobody answers.
//
// In test mode every message meant for a business goes to one test number
// instead (the developer plays the administrator), with a header naming the
// real place and number.
package outreach

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ModeOff  = "off"
	ModeTest = "test" // all business messages go to TestTo
	ModeLive = "live" // messages go to the real business number

	FromZiz      = "ziz"
	FromBusiness = "business"

	StatusOpen = "open"

	maxAge = 24 * time.Hour // an open thread older than this is dropped
)

type Sender interface {
	Send(ctx context.Context, to, text string) error
}

type Message struct {
	From string    `json:"from"` // FromZiz | FromBusiness
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

type Thread struct {
	ID        string    `json:"id"`
	Owner     string    `json:"owner"`                // the person Ziz acts for (their handle)
	Business  string    `json:"business"`             // "Хинкальная на Кунаева"
	Phone     string    `json:"phone"`                // the business's real number, +7…
	Target    string    `json:"target"`               // the number actually written to (Phone, or the test number)
	ReplyTo   string    `json:"reply_to,omitempty"`   // WhatsApp handle the replies came from
	ReplyMode string    `json:"reply_mode,omitempty"` // mode in which ReplyTo was verified
	Purpose   string    `json:"purpose"`
	Status    string    `json:"status"` // open | confirmed | declined | cancelled | expired
	Summary   string    `json:"summary,omitempty"`
	Messages  []Message `json:"messages"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Nudged    bool      `json:"nudged,omitempty"` // the person was told the business is silent
	// TestLabel is a visible 1–8 venue number for one parallel RFQ. In test
	// mode the same human receives every message, so their reply "2: ..."
	// must route to thread 2 instead of merely the most recent open thread.
	TestLabel int `json:"test_label,omitempty"`
}

// Waiting reports whether Ziz wrote last and is waiting for the business.
func (t Thread) Waiting() bool {
	return t.Status == StatusOpen && len(t.Messages) > 0 && t.Messages[len(t.Messages)-1].From == FromZiz
}

type Service struct {
	Mode    string
	TestTo  string        // +7…, required in test mode
	Timeout time.Duration // how long to wait for an answer before telling the person

	mu      sync.Mutex
	path    string
	send    Sender
	threads []*Thread
	now     func() time.Time
}

// Open loads data/outreach.json. send delivers to "wa:+7…" handles.
func Open(dir string, send Sender, mode, testTo string, timeout time.Duration) (*Service, error) {
	s := &Service{Mode: mode, TestTo: testTo, Timeout: timeout, path: filepath.Join(dir, "outreach.json"), send: send, now: time.Now}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.threads); err != nil {
			return nil, fmt.Errorf("outreach.json: %w", err)
		}
	}
	return s, nil
}

// Status is a one-line description for logs and `ziz doctor`.
func (s *Service) Status() string {
	if err := s.enabled(); err != nil {
		return err.Error()
	}
	if s.Mode == ModeTest {
		return "тест: все сообщения заведениям уходят на " + s.TestTo
	}
	return "боевой режим: пишу заведениям напрямую"
}

func (s *Service) enabled() error {
	switch {
	case s == nil || s.Mode == ModeOff || s.Mode == "":
		return errors.New("переписка с заведениями выключена (ZIZ_OUTREACH=off)")
	case s.Mode == ModeTest && NormalizePhone(s.TestTo) == "":
		return errors.New("тестовый режим без номера: задай ZIZ_OUTREACH_TEST_TO=+7…")
	case s.Mode != ModeTest && s.Mode != ModeLive:
		return fmt.Errorf("неизвестный ZIZ_OUTREACH=%q (off | test | live)", s.Mode)
	}
	return nil
}

// Start opens a thread with a business and sends the first message. If the
// person already has an open thread with the same number, the message is
// added to it instead.
func (s *Service) Start(ctx context.Context, owner, business, phone, purpose, text string) (Thread, error) {
	return s.start(ctx, owner, business, phone, purpose, text, 0, false)
}

// StartRFQ opens a numbered child thread of a parallel request. Number is
// only used in test mode; live WhatsApp recipients never see test metadata.
func (s *Service) StartRFQ(ctx context.Context, owner, business, phone, purpose, text string, number int) (Thread, error) {
	if number < 1 || number > 99 {
		return Thread{}, errors.New("номер места должен быть от 1 до 99")
	}
	// An RFQ needs its own child thread even when another active RFQ happens
	// to ask the same venue. Ordinary Start keeps its historic reuse rule.
	return s.start(ctx, owner, business, phone, purpose, text, number, true)
}

func (s *Service) start(ctx context.Context, owner, business, phone, purpose, text string, testLabel int, forceNew bool) (Thread, error) {
	if err := s.enabled(); err != nil {
		return Thread{}, err
	}
	phone = NormalizePhone(phone)
	if phone == "" {
		return Thread{}, errors.New("нужен номер заведения в формате +7…")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Thread{}, errors.New("пустое сообщение")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	now := s.now()
	var t *Thread
	if !forceNew {
		t = s.find(func(t *Thread) bool { return t.Owner == owner && t.Phone == phone && t.Status == StatusOpen })
	}
	isNew := t == nil
	if isNew {
		target := phone
		if s.Mode == ModeTest {
			target = NormalizePhone(s.TestTo)
		}
		if s.Mode == ModeTest && testLabel > 0 {
			testLabel = s.freeTestLabel(testLabel)
		}
		t = &Thread{ID: newID(), Owner: owner, Business: strings.TrimSpace(business), Phone: phone, Target: target,
			Purpose: strings.TrimSpace(purpose), Status: StatusOpen, Created: now, TestLabel: testLabel}
	}

	out := text
	if s.Mode == ModeTest && isNew {
		if t.TestLabel > 0 {
			out = fmt.Sprintf("[Место %d: %s]\nТред %s. Ответь как администратор. Чтобы ответ попал сюда, начни сообщение с «%d:».\n\n%s",
				t.TestLabel, t.Business, t.ID, t.TestLabel, text)
		} else {
			out = fmt.Sprintf("🧪 ТЕСТ Ziz · переписка %s\nНа самом деле это сообщение для «%s» (%s). Ответь как их администратор.\n\n%s",
				t.ID, t.Business, t.Phone, text)
		}
	}
	address, err := s.address(t)
	if err != nil {
		return Thread{}, err
	}
	if err := s.send.Send(ctx, address, out); err != nil {
		return Thread{}, fmt.Errorf("не удалось отправить в WhatsApp: %w", err)
	}
	t.Messages = append(t.Messages, Message{From: FromZiz, Text: text, At: now})
	t.Updated, t.Nudged = now, false
	if isNew {
		s.threads = append(s.threads, t)
	}
	return *t, s.save()
}

// Reply sends another message in an open thread of owner.
func (s *Service) Reply(ctx context.Context, owner, id, text string) (Thread, error) {
	if err := s.enabled(); err != nil {
		return Thread{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.resolve(owner, id)
	if err != nil {
		return Thread{}, err
	}
	if t.Status != StatusOpen {
		return Thread{}, fmt.Errorf("переписка %s уже закрыта (%s)", id, t.Status)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Thread{}, errors.New("пустое сообщение")
	}
	address, err := s.address(t)
	if err != nil {
		return Thread{}, err
	}
	if err := s.send.Send(ctx, address, text); err != nil {
		return Thread{}, fmt.Errorf("не удалось отправить в WhatsApp: %w", err)
	}
	now := s.now()
	t.Messages = append(t.Messages, Message{From: FromZiz, Text: text, At: now})
	t.Updated, t.Nudged = now, false
	return *t, s.save()
}

// Close ends a thread with a result.
func (s *Service) Close(owner, id, status, summary string) (Thread, error) {
	switch status {
	case "confirmed", "declined", "cancelled":
	default:
		return Thread{}, fmt.Errorf("status должен быть confirmed | declined | cancelled, а не %q", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.resolve(owner, id)
	if err != nil {
		return Thread{}, err
	}
	t.Status, t.Summary, t.Updated = status, strings.TrimSpace(summary), s.now()
	return *t, s.save()
}

// Active lists owner's open threads, oldest first.
func (s *Service) Active(owner string) []Thread {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	var out []Thread
	for _, t := range s.threads {
		if t.Owner == owner && t.Status == StatusOpen {
			out = append(out, *t)
		}
	}
	return out
}

// Incoming checks whether a WhatsApp message comes from a business Ziz is
// talking to. If so it is recorded and the thread returned. handle is the
// chat it came from ("wa:…"), identities its phone numbers ("+7…").
func (s *Service) Incoming(handle string, identities []string, text string) (Thread, bool) {
	if s == nil || s.enabled() != nil || !strings.HasPrefix(handle, "wa:") || strings.TrimSpace(text) == "" {
		return Thread{}, false
	}
	phones := map[string]bool{}
	for _, id := range append([]string{strings.TrimPrefix(handle, "wa:")}, identities...) {
		if p := NormalizePhone(id); p != "" {
			phones[p] = true
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	var best, labeled *Thread
	label, body := testReplyLabel(text)
	for _, t := range s.threads {
		if t.Status != StatusOpen || t.Owner == handle {
			continue
		}
		target := t.Phone
		if s.Mode == ModeTest {
			target = NormalizePhone(s.TestTo)
		}
		if phones[target] || (s.Mode == ModeLive && t.ReplyMode == ModeLive && t.ReplyTo != "" && t.ReplyTo == handle) {
			if best == nil || t.Updated.After(best.Updated) {
				best = t
			}
			if label > 0 && t.TestLabel == label && (labeled == nil || t.Updated.After(labeled.Updated)) {
				labeled = t
			}
		}
	}
	if labeled != nil {
		best = labeled
	} else {
		label = 0 // a normal chat beginning with "1:" keeps old routing/text
	}
	if best == nil {
		return Thread{}, false
	}
	now := s.now()
	if label > 0 {
		text = body
	}
	best.Messages = append(best.Messages, Message{From: FromBusiness, Text: strings.TrimSpace(text), At: now})
	best.ReplyTo, best.ReplyMode, best.Updated, best.Nudged = handle, s.Mode, now, false
	_ = s.save()
	return *best, true
}

// testReplyLabel accepts the compact "N: ответ" form printed in StartRFQ's
// test header. Non-RFQ conversations deliberately keep their old routing.
func testReplyLabel(text string) (label int, body string) {
	text = strings.TrimSpace(text)
	colon := strings.IndexByte(text, ':')
	if colon < 1 || colon > 2 {
		return 0, text
	}
	label, err := strconv.Atoi(text[:colon])
	if err != nil || label < 1 || label > 99 {
		return 0, text
	}
	body = strings.TrimSpace(text[colon+1:])
	if body == "" {
		return 0, text
	}
	return label, body
}

// freeTestLabel keeps labels unique across all currently open test threads.
// That matters when one person has two RFQs at once: "2:" must remain
// unambiguous even though both RFQs number their venues from one internally.
func (s *Service) freeTestLabel(preferred int) int {
	used := map[int]bool{}
	for _, t := range s.threads {
		if t.Status == StatusOpen && t.TestLabel > 0 {
			used[t.TestLabel] = true
		}
	}
	if !used[preferred] {
		return preferred
	}
	for label := 1; label <= 99; label++ {
		if !used[label] {
			return label
		}
	}
	return preferred // unreachable in practice; preserve a usable header
}

// Stale returns threads where the business hasn't answered within Timeout,
// each once (until the next message).
func (s *Service) Stale() []Thread {
	if s == nil || s.Timeout <= 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	var out []Thread
	now := s.now()
	for _, t := range s.threads {
		if t.Waiting() && !t.Nudged && now.Sub(t.Updated) >= s.Timeout {
			t.Nudged = true
			out = append(out, *t)
		}
	}
	if len(out) > 0 {
		_ = s.save()
	}
	return out
}

// ---- internals (mu held) ----

// resolve finds owner's thread by what the model passed as chat_id. Models
// garble ids («#bf4d42b», «BF4D42B», the business phone, its name), so it
// accepts those too, and with a single open thread it simply takes that one.
func (s *Service) resolve(owner, ref string) (*Thread, error) {
	ref = strings.ToLower(strings.Trim(strings.TrimSpace(ref), "#«»\"' "))
	if t := s.find(func(t *Thread) bool { return t.Owner == owner && t.ID == ref }); t != nil {
		return t, nil
	}
	if ph := NormalizePhone(ref); ph != "" {
		if t := s.find(func(t *Thread) bool { return t.Owner == owner && t.Status == StatusOpen && t.Phone == ph }); t != nil {
			return t, nil
		}
	}
	var open []*Thread
	for _, t := range s.threads {
		if t.Owner == owner && t.Status == StatusOpen {
			open = append(open, t)
		}
	}
	if ref != "" {
		var byName []*Thread
		for _, t := range open {
			if strings.Contains(strings.ToLower(t.Business), ref) || strings.Contains(ref, t.ID) {
				byName = append(byName, t)
			}
		}
		if len(byName) == 1 {
			return byName[0], nil
		}
	}
	switch len(open) {
	case 1:
		return open[0], nil
	case 0:
		return nil, errors.New("открытых переписок нет — начни новую через contact_business")
	}
	var ids []string
	for _, t := range open {
		ids = append(ids, t.ID+" ("+t.Business+")")
	}
	return nil, fmt.Errorf("переписка %q не найдена; открытые: %s", ref, strings.Join(ids, ", "))
}

func (s *Service) find(match func(*Thread) bool) *Thread {
	for i := len(s.threads) - 1; i >= 0; i-- {
		if match(s.threads[i]) {
			return s.threads[i]
		}
	}
	return nil
}

func (s *Service) expire() {
	now := s.now()
	for _, t := range s.threads {
		if t.Status == StatusOpen && now.Sub(t.Created) > maxAge {
			t.Status = "expired"
		}
	}
	// keep the file small: closed threads older than a week go away
	s.threads = slices.DeleteFunc(s.threads, func(t *Thread) bool {
		return t.Status != StatusOpen && now.Sub(t.Updated) > 7*24*time.Hour
	})
}

func (s *Service) save() error {
	b, err := json.MarshalIndent(s.threads, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "b" + hex.EncodeToString(b)
}

// NormalizePhone turns "+7 701 123-45-67", "87011234567", "7011234567",
// "77011234567@s.whatsapp.net" or a wa.me link into "+77011234567".
// Returns "" for anything that isn't a phone number (e.g. a WhatsApp LID).
func NormalizePhone(s string) string {
	if strings.HasSuffix(s, "@lid") {
		return ""
	}
	if user, _, isJID := strings.Cut(s, "@"); isJID {
		s, _, _ = strings.Cut(user, ":") // device suffix: 7701…:12@s.whatsapp.net
	}
	var d []byte
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d = append(d, byte(r))
		}
	}
	switch {
	case len(d) == 11 && d[0] == '8':
		d[0] = '7'
	case len(d) == 10:
		d = append([]byte{'7'}, d...)
	}
	if len(d) < 11 || len(d) > 15 {
		return ""
	}
	return "+" + string(d)
}
