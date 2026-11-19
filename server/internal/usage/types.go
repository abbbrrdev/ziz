// Package usage records Ziz's paid-service use without retaining prompts,
// replies, audio, URLs, or a person's original handle.
package usage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

const PricesUpdated = "2026-11-17"

const (
	FeatureChat      = "chat"
	FeatureDocs      = "docs"
	FeatureResearch  = "research"
	FeatureTTS       = "tts"
	FeatureSTT       = "stt"
	FeatureSearch    = "search"
	FeatureMemory    = "memory"
	FeatureCalls     = "calls"
	FeatureSites     = "sites"
	FeaturePhoto     = "photo"
	FeatureMail      = "mail"
	FeatureBrowser   = "browser"
	FeatureNewUser   = "new_user"
	FeatureStickers  = "stickers"
	FeatureComputer  = "computer"
	FeaturePhotoEdit = "photo_edit"
	FeatureFlights   = "flights"
)

// Event contains only counters and routing metadata. UserHash is SHA-256 of
// the internal handle; raw handles and all user-controlled content are absent
// by design.
type Event struct {
	At             time.Time `json:"at"`
	UserHash       string    `json:"user_hash,omitempty"`
	Feature        string    `json:"feature"`
	Provider       string    `json:"provider"`
	Model          string    `json:"model,omitempty"`
	InputTokens    int64     `json:"input_tokens,omitempty"`
	OutputTokens   int64     `json:"output_tokens,omitempty"`
	CachedInput    int64     `json:"cached_input_tokens,omitempty"`
	Requests       int64     `json:"requests,omitempty"`
	AudioSeconds   float64   `json:"audio_seconds,omitempty"`
	TTSCharacters  int64     `json:"tts_characters,omitempty"`
	CallMinutes    float64   `json:"call_minutes,omitempty"`
	BrowserMinutes float64   `json:"browser_minutes,omitempty"`
	// NewUserSource is set only by onboarding admission events. It has no
	// personal data and lets an operator compare invite/waitlist/open growth.
	NewUserSource string  `json:"new_user_source,omitempty"`
	CostUSD       float64 `json:"cost_usd"`
}

// Context carries attribution across model and MCP interfaces without adding
// owner fields to their public request types.
type Context struct {
	Owner, Feature string
}

type contextKey struct{}

func With(ctx context.Context, owner, feature string) context.Context {
	return context.WithValue(ctx, contextKey{}, Context{Owner: owner, Feature: feature})
}

func FromContext(ctx context.Context) Context {
	value, _ := ctx.Value(contextKey{}).(Context)
	return value
}

func HashUser(handle string) string {
	if handle == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(handle))
	return hex.EncodeToString(sum[:])
}
