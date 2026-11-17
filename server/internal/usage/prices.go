package usage

import (
	"fmt"
	"strings"
)

// Price is USD per named unit. PricesUpdated declares the date at which this
// small in-code table was reviewed; provider invoices remain authoritative.
type Price struct {
	InputPerMillion       float64
	OutputPerMillion      float64
	CachedInputPerMillion float64
	RequestUSD            float64
	AudioMinuteUSD        float64
	TTSCharacterUSD       float64
	CallMinuteUSD         float64
	BrowserMinuteUSD      float64
}

var prices = map[string]Price{
	// OpenAI standard prices, reviewed 2026-11-17.
	"openai/gpt-6-luna":    {InputPerMillion: .05, OutputPerMillion: .25, CachedInputPerMillion: .005},
	"openai/gpt-6-sol":     {InputPerMillion: 1, OutputPerMillion: 5, CachedInputPerMillion: .05},
	"openai/gpt-6.1-sol":   {InputPerMillion: 1, OutputPerMillion: 5, CachedInputPerMillion: .05},
	"openai/gpt-6.1-terra": {InputPerMillion: .5, OutputPerMillion: 2.5, CachedInputPerMillion: .025},
	"openai/gpt-6-astra":   {InputPerMillion: 5, OutputPerMillion: 25, CachedInputPerMillion: .5},
	"openai/gpt-4.1":       {InputPerMillion: 2, OutputPerMillion: 8, CachedInputPerMillion: .5},
	"openai/gpt-4.1-mini":  {InputPerMillion: .4, OutputPerMillion: 1.6, CachedInputPerMillion: .1},
	"openai/gpt-4o":        {InputPerMillion: 2.5, OutputPerMillion: 10, CachedInputPerMillion: 1.25},
	"openai/gpt-4o-mini":   {InputPerMillion: .15, OutputPerMillion: .6, CachedInputPerMillion: .075},
	// Anthropic native Messages API prices, reviewed 2026-11-17.
	"anthropic/claude-sonnet-5":     {InputPerMillion: 2, OutputPerMillion: 10, CachedInputPerMillion: .2},
	"anthropic/claude-sonnet-5-5":   {InputPerMillion: 2, OutputPerMillion: 10, CachedInputPerMillion: .2},
	"anthropic/claude-haiku-4-5":    {InputPerMillion: 1, OutputPerMillion: 5, CachedInputPerMillion: .1},
	"anthropic/claude-haiku-5-5":    {InputPerMillion: 1, OutputPerMillion: 5, CachedInputPerMillion: .1},
	"openai/text-embedding-3-small": {InputPerMillion: .02},
	"openai/text-embedding-3-large": {InputPerMillion: .13},
	"openai/tts-1":                  {TTSCharacterUSD: .000015},
	"openai/tts-1-hd":               {TTSCharacterUSD: .00003},
	"openai/gpt-4o-mini-transcribe": {AudioMinuteUSD: .003},
	"openai/gpt-4o-transcribe":      {AudioMinuteUSD: .006},
	"openai/gpt-transcribe":         {AudioMinuteUSD: .0045},
	// Realtime has separate audio input/output rates. A call's wall duration
	// is an intentionally conservative active two-way estimate: 600 input
	// tokens/min at $32/M plus 1200 output tokens/min at $64/M.
	"openai/gpt-realtime-2.1":      {AudioMinuteUSD: .096},
	"openai/gpt-realtime-2.1-mini": {AudioMinuteUSD: .03},
	// Parallel Search's advertised entry tier is $0.001 per search request.
	"parallel/web_search": {RequestUSD: .001},
	// Zadarma Kazakhstan Standard landline rate; mobile destinations may be
	// higher, so this is an estimate rather than an invoice reconciliation.
	"zadarma/outbound": {CallMinuteUSD: .04},
	"zadarma/hold":     {CallMinuteUSD: .04},
	"zadarma/inbound":  {}, // virtual-number incoming calls are free
	// Browserbase Developer overage is $0.12 per browser hour. Included plan
	// quotas are not knowable per event, so this remains an overage estimate.
	"browserbase/mcp": {BrowserMinuteUSD: .002},
	// gpt-image-1-mini official per-image price at medium quality, 1024×1024
	// (the only square size it accepts — Ziz downscales to 512×512 itself).
	// developers.openai.com/api/docs/models/gpt-image-1-mini, reviewed 2026-11-17.
	"openai/gpt-image-1-mini": {RequestUSD: .011},
	// Local use is deliberately recorded, but is not a metered cloud charge.
	"local/*": {},
}

func priceFor(provider, model string) (Price, bool) {
	key := strings.ToLower(strings.TrimSpace(provider)) + "/" + strings.ToLower(strings.TrimSpace(model))
	if p, ok := prices[key]; ok {
		return p, true
	}
	if p, ok := prices[strings.ToLower(strings.TrimSpace(provider))+"/*"]; ok {
		return p, true
	}
	return Price{}, false
}

// Estimate returns zero and a stable warning key when no reviewed price is
// available. This is intentional: an incorrect charge is worse than an
// explicit zero estimate.
func Estimate(e Event) (float64, string) {
	p, ok := priceFor(e.Provider, e.Model)
	if !ok {
		return 0, fmt.Sprintf("%s/%s", e.Provider, e.Model)
	}
	uncachedInput := max(e.InputTokens-e.CachedInput, int64(0))
	cost := float64(uncachedInput)*p.InputPerMillion/1_000_000 +
		float64(e.OutputTokens)*p.OutputPerMillion/1_000_000 +
		float64(e.CachedInput)*p.CachedInputPerMillion/1_000_000 +
		float64(e.Requests)*p.RequestUSD +
		e.AudioSeconds/60*p.AudioMinuteUSD +
		float64(e.TTSCharacters)*p.TTSCharacterUSD +
		e.CallMinutes*p.CallMinuteUSD +
		e.BrowserMinutes*p.BrowserMinuteUSD
	return cost, ""
}
