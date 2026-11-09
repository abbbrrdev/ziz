package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// OneTimeLink creates short lived, HMAC-signed bearer links. Consume succeeds
// once per token; callers should avoid putting personally identifying data in value.
type OneTimeLink struct {
	key  []byte
	ttl  time.Duration
	mu   sync.Mutex
	used map[string]time.Time
	now  func() time.Time
}

func NewOneTimeLink(key []byte, ttl time.Duration) (*OneTimeLink, error) {
	if len(key) < 32 {
		return nil, errors.New("web: one-time link requires a 32-byte secret")
	}
	if ttl <= 0 {
		return nil, errors.New("web: one-time link TTL must be positive")
	}
	return &OneTimeLink{key: append([]byte(nil), key...), ttl: ttl, used: map[string]time.Time{}, now: time.Now}, nil
}

type linkPayload struct {
	ID      string `json:"i"`
	Value   string `json:"v"`
	Expires int64  `json:"e"`
}

func (l *OneTimeLink) Issue(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", errors.New("web: empty one-time link value")
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	p := linkPayload{ID: base64.RawURLEncoding.EncodeToString(b), Value: value, Expires: l.now().Add(l.ttl).Unix()}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, l.key)
	_, _ = mac.Write([]byte(body))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return body + "." + sig, nil
}

func (l *OneTimeLink) Consume(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", errors.New("web: invalid one-time link")
	}
	mac := hmac.New(sha256.New, l.key)
	_, _ = mac.Write([]byte(parts[0]))
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return "", errors.New("web: invalid one-time link signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", errors.New("web: invalid one-time link")
	}
	var p linkPayload
	if json.Unmarshal(raw, &p) != nil || p.ID == "" || p.Value == "" || p.Expires <= l.now().Unix() {
		return "", errors.New("web: expired one-time link")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for id, exp := range l.used {
		if !exp.After(now) {
			delete(l.used, id)
		}
	}
	if exp, ok := l.used[p.ID]; ok && exp.After(now) {
		return "", errors.New("web: one-time link already used")
	}
	l.used[p.ID] = time.Unix(p.Expires, 0)
	return p.Value, nil
}
