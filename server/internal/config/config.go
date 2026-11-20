// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Asia/Almaty works even on minimal servers without tzdata

	"github.com/rauan/ziz/internal/crypt"
)

const (
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"

	ChannelTelegram = "telegram"
	ChannelIMessage = "imessage"
	ChannelWhatsApp = "whatsapp" // plugin, built from the whatsapp/ module
)

type Config struct {
	Provider       string // anthropic | openai
	APIKey         string // key of the chosen provider
	Model          string
	Reasoning      string          // OpenAI reasoning effort: none | low | medium | high
	Channels       []string        // telegram and/or imessage
	TelegramToken  string          // from @BotFather
	AllowedHandles map[string]bool // empty = everyone may talk to Ziz
	Access         string          // ZIZ_ACCESS: allowlist | invite | open
	NewUsersPerDay int             // ZIZ_NEW_USERS_PER_DAY: cap for open access
	InvitesPerUser int             // ZIZ_INVITES_PER_USER: reserved invite allowance for future self-invites
	PrivacyURL     string          // ZIZ_PRIVACY_URL shown during onboarding
	PrivacyVersion string          // ZIZ_PRIVACY_VERSION records the accepted policy
	ChatDB         string
	DataDir        string
	HTTPAddr       string
	HTTPToken      string // ZIZ_HTTP_TOKEN: required Bearer token for /v1/chat and /v1/send
	PollInterval   time.Duration
	Location       *time.Location
	DefaultCity    int // kino.kz city id: 1 = Астана, 2 = Алматы

	// OpenAIKey is set whenever OPENAI_API_KEY is present, regardless of
	// Provider — voice transcription always goes through OpenAI even when
	// the chat model is Anthropic. Empty means voice is unsupported.
	OpenAIKey string
	STTModel  string  // OpenAI audio transcription model, ZIZ_STT_MODEL
	TTS       bool    // ZIZ_TTS=on|off, outgoing Ogg/Opus voice replies
	TTSVoice  string  // ZIZ_TTS_VOICE, OpenAI voice name
	TTSSpeed  float64 // ZIZ_TTS_SPEED, 0.25–4; elder replies use a slower multiplier

	MCPServers []MCPServer // ZIZ_MCP_SERVERS=name=url,name2=url2

	// Local model (OpenAI-compatible server, e.g. Ollama) tried before the cloud one.
	LocalURL      string        // ZIZ_LOCAL_URL, e.g. http://127.0.0.1:11434/v1; empty = cloud only
	LocalModel    string        // ZIZ_LOCAL_MODEL, e.g. qwen3:8b
	LocalKey      string        // ZIZ_LOCAL_KEY, optional
	LocalNoThink  bool          // ZIZ_LOCAL_THINK=off (default for Qwen3 thinking checkpoints): skip the thinking phase
	LocalTimeout  time.Duration // ZIZ_LOCAL_TIMEOUT, per local call
	Router        string        // ZIZ_ROUTER: local-first | cloud | local
	LocalMaxSteps int           // ZIZ_LOCAL_MAX_STEPS: model calls per message before escalating
	LocalMaxInput int           // ZIZ_LOCAL_MAX_INPUT: longer messages go straight to the cloud

	TwoGISKey string // ZIZ_2GIS_KEY: 2GIS Catalog API key (places, phones); empty = no place search

	// Ziz writing to businesses (restaurants, barbers…) in WhatsApp on the person's behalf.
	Outreach        string        // ZIZ_OUTREACH: off | test | live (default test)
	OutreachTestTo  string        // ZIZ_OUTREACH_TEST_TO: in test mode every business message goes here (+7…)
	OutreachTimeout time.Duration // ZIZ_OUTREACH_TIMEOUT: tell the person if the business is silent this long
	// RFQ enables a parallel request for proposals. Its deadline defaults to
	// three hours; the feature is opt-in so existing booking behaviour stays
	// unchanged until explicitly enabled.
	RFQ        bool          // ZIZ_RFQ=on
	RFQTimeout time.Duration // ZIZ_RFQ_TIMEOUT, default 3h

	// Phone calls to businesses: SIP (Zadarma PBX extension) + OpenAI Realtime voice.
	Calls       string // ZIZ_CALLS: off | test | live (default test; test calls go to ZIZ_OUTREACH_TEST_TO)
	SIPServer   string // ZIZ_SIP_SERVER, e.g. pbx.zadarma.com
	SIPUser     string // ZIZ_SIP_USER, e.g. 560107-100
	SIPPassword string // ZIZ_SIP_PASSWORD
	CallerID    string // ZIZ_CALLER_ID, informational (set in the provider's panel)
	STUN        string // ZIZ_STUN, default stun.l.google.com:19302; "off" to disable
	VoiceModel  string // ZIZ_VOICE_MODEL, default gpt-realtime-2.1
	Voice       string // ZIZ_VOICE, default marin
	DialFormat  string // ZIZ_DIAL_FORMAT: 8 (default) | 7 | + — how the PBX wants Kazakh numbers
	// CallMax caps how long one call may run (docs/tasks/05-calls.md).
	CallMax time.Duration // ZIZ_CALL_MAX, default 5m
	// CallsUserMaxDay caps phone calls placed for one person per day
	// (call_business + call_me combined) — real money, unlike a reminder.
	CallsUserMaxDay int // ZIZ_CALLS_USER_MAX_DAY, default 5
	// HoldMax caps one «повиси на линии» call (hold_for_me, задача 15);
	// HoldPerDay caps such calls per person per day; HoldAllow lists numbers
	// that may really be dialled in test mode (besides ZIZ_OUTREACH_TEST_TO).
	HoldMax    time.Duration // ZIZ_HOLD_MAX, default 60m
	HoldPerDay int           // ZIZ_HOLD_PER_DAY, default 3
	HoldAllow  []string      // ZIZ_HOLD_ALLOW: comma-separated +7… numbers

	// Ziz Desktop: the Mac app that lets Ziz use the person's computer.
	DesktopAddr  string // ZIZ_DESKTOP_ADDR, e.g. 100.95.143.21:8788 (Tailscale); empty = off
	DesktopURL   string // ZIZ_DESKTOP_URL: how computers reach the server (goes into connection codes)
	DesktopToken string // ZIZ_DESKTOP_TOKEN (optional, legacy): one computer «Мой компьютер» with this token
	DesktopOwner string // ZIZ_DESKTOP_OWNER: who helps with that computer (chat handle, e.g. tg:627500744)
	// ComputerModel is the ordinary tool-calling model agent-desktop
	// (задача 44/45) drives through internal/desktop.AgentDesktopRunner —
	// the only engine for a person's real computer; a client that never
	// reported an agent-desktop version gets a friendly refusal instead
	// (internal/desktop.DispatchRunner), never this model.
	ComputerModel           string // ZIZ_COMPUTER_MODEL
	DesktopSnapshotMaxNodes int    // ZIZ_DESKTOP_SNAPSHOT_MAX_NODES, default 300
	BrowserBin              string // ZIZ_BROWSER_BIN: Chromium executable (default google-chrome-stable)
	BrowserMax              int    // ZIZ_BROWSER_MAX: simultaneous cloud browser sessions (default 2)
	// Browserbase is a separate hosted MCP browser. It deliberately does not
	// share ZIZ_BROWSER_* limits with the local Chromium/CDP implementation.
	Browserbase          bool      // ZIZ_BROWSERBASE=on
	BrowserMCP           MCPServer // browser MCP, never exposed as generic agent tools
	BrowserMaxSteps      int       // ZIZ_BROWSER_MAX_STEPS, default 12
	BrowserDailySessions int       // ZIZ_BROWSER_DAILY_SESSIONS, default 3 per user
	BrowserDenyDomains   []string  // built-ins plus ZIZ_BROWSER_DENY_DOMAINS
	DesktopOpen          bool      // ZIZ_DESKTOP_REGISTER=open (default) lets freshly installed apps register themselves
	VisionModel          string    // ZIZ_VISION_MODEL: OpenAI model that looks at the screen on ⌃⌥ (default: ZIZ_MODEL for OpenAI)
	ZadarmaKey           string    // ZIZ_ZADARMA_KEY, optional: balance in doctor
	ZadarmaSecret        string    // ZIZ_ZADARMA_SECRET

	// IMessage enables the authenticated relay API. It is deliberately a
	// separate opt-in from ZIZ_CHANNEL: without it neither the listener nor
	// an iMessage sender is created on the Linux server.
	IMessage                 bool              // ZIZ_IMESSAGE=on
	IMessageAddr             string            // ZIZ_IMESSAGE_ADDR, Tailscale listener
	IMessageRelayTokenHash   [sha256.Size]byte // SHA-256(ZIZ_IMESSAGE_RELAY_TOKEN), never plaintext
	IMessageRelayAlertAfter  time.Duration     // ZIZ_IMESSAGE_RELAY_ALERT_AFTER, default 5m
	IMessageRelayAlertRepeat time.Duration     // ZIZ_IMESSAGE_RELAY_ALERT_REPEAT, default 2h

	// Public HTTPS endpoint (OAuth callbacks, webhooks, one-time links),
	// separate from the unauthenticated local panel. See docs/tasks/00-public-url.md.
	PublicAddr string // ZIZ_PUBLIC_ADDR, default 127.0.0.1:8790
	PublicURL  string // ZIZ_PUBLIC_URL, e.g. https://ziz.example.kz; empty = no public features

	SecretKey []byte // ZIZ_SECRET_KEY, 32 bytes base64: encrypts OAuth tokens and the like at rest

	// Memory enables an encrypted long-term personal RAG index. It is kept
	// separate from state.json so turning it off preserves the old history.
	Memory              bool   // ZIZ_MEMORY=on
	MemoryRetentionDays int    // ZIZ_MEMORY_RETENTION_DAYS, default 365
	MemoryEmbeddings    string // ZIZ_MEMORY_EMBEDDINGS: ollama | openai
	MemoryOpenAIModel   string // ZIZ_MEMORY_OPENAI_MODEL
	MemoryOllamaURL     string // ZIZ_MEMORY_OLLAMA_URL
	MemoryOllamaModel   string // ZIZ_MEMORY_OLLAMA_MODEL

	// Gmail (and later Calendar) on a person's behalf. See docs/tasks/01-mail.md.
	GoogleClientID     string        // ZIZ_GOOGLE_CLIENT_ID
	GoogleClientSecret string        // ZIZ_GOOGLE_CLIENT_SECRET
	MailPoll           time.Duration // ZIZ_MAIL_POLL: how often to check connected mailboxes for new mail
	MailTestTo         string        // ZIZ_MAIL_TEST_TO: in test mode (ZIZ_OUTREACH=test), replies to strangers go here instead
	MailNotifyLimit    int           // ZIZ_MAIL_NOTIFY_LIMIT: proactive "important mail" pings per person per day

	// Ziz writing first: followups (internal/task, Kind=followup) on top of
	// the Task/Advance engine. See docs/tasks/03-proactive.md. Quiet hours
	// are fixed at 22:00–09:00, same as mail (internal/mail.QuietHours) —
	// not worth a separate knob for the same policy.
	ProactiveMaxDay         int               // ZIZ_PROACTIVE_MAX_DAY: followup wake-ups per person per day
	RecipesMax              int               // ZIZ_RECIPES_MAX: enabled or draft automations per person
	GitHubOAuthClientID     string            // ZIZ_GITHUB_OAUTH_CLIENT_ID
	GitHubOAuthClientSecret string            // ZIZ_GITHUB_OAUTH_CLIENT_SECRET
	OperatorChat            string            // ZIZ_OPERATOR_CHAT: Telegram group handle (tg:-100…); empty disables handoff
	Operators               map[string]string // ZIZ_OPERATORS: tg:<id>=display name pairs allowed to operate
	// Usage records only counters and pseudonymous owner hashes in data/usage.
	Usage              bool    // ZIZ_USAGE=on
	UsageDailyReport   string  // ZIZ_USAGE_DAILY_REPORT=off|HH:MM
	UsageDailyLimitUSD float64 // ZIZ_USAGE_DAILY_LIMIT_USD; 0 disables alert

	// Group chats are opt-in. In test mode only the explicit allow-list is
	// served; all other groups get one short notice and Ziz leaves them.
	Groups      string          // ZIZ_GROUPS: off | test | live
	GroupAllow  map[string]bool // ZIZ_GROUP_ALLOW: tgg:/wag:/img: handles
	GroupMaxDay int             // ZIZ_GROUP_MAX_DAY, replies per group per local day
	// GroupCatchup retains explicitly opted-in group text in separate
	// AES-GCM files. It stays off unless both this flag and a secret key exist.
	GroupCatchup      bool // ZIZ_GROUP_CATCHUP=on
	GroupHistoryHours int  // ZIZ_GROUP_HISTORY_HOURS, 1–48 (default 48)
	// IMessageGroups remains off until the task-6 relay is deployed. The
	// ordinary local chat.db bridge can read style 43 safely once enabled.
	IMessageGroups bool // ZIZ_IMESSAGE_GROUPS=on, requires task 6
	// TGWidgets sends live Telegram Widgets (Bot API 10.4) instead of the
	// task-13 button card, but only in a private Telegram chat — widgets are
	// production-ready there only (core.telegram.org/bots/widgets).
	TGWidgets bool // ZIZ_TG_WIDGETS=on
	// Buttons enables compact callback buttons from ask_choice. Detailed
	// show_options cards keep their existing channel-specific behaviour.
	Buttons bool // ZIZ_BUTTONS=on
	// Mobile enables /v1/mobile/* on the public web server (ZIZ_PUBLIC_ADDR)
	// for the Ziz mobile app (задача 48): sign-in by code, the same "ziz"
	// chat as the messenger, a real skills catalog. MobileOrigins is the
	// CORS allow-list for the web preview build only — native apps don't
	// send an Origin header and are unaffected.
	Mobile        bool     // ZIZ_MOBILE=on
	MobileOrigins []string // ZIZ_MOBILE_ORIGINS, comma-separated
	// TGBusiness enables isolated Telegram Business inbox drafts. It is off by
	// default: another person's direct messages are sensitive even though the
	// Bot API grants the bot access to them.
	TGBusiness        bool   // ZIZ_TG_BUSINESS=on
	TGBusinessTTLDays int    // ZIZ_TG_BUSINESS_TTL_DAYS, default 7
	TGBusinessTestTo  string // ZIZ_TG_BUSINESS_TEST_TO=tg:<chat_id>, optional test-only recipient
	// Photos enables one cloud vision classification for incoming images. It
	// remains opt-in because a photo is sent to the configured model provider.
	Photos     bool   // ZIZ_PHOTOS=on
	PhotoShop  bool   // ZIZ_PHOTO_SHOP=on: identify a purchasable item and search KZ stores
	PhotoModel string // ZIZ_PHOTO_MODEL, default ZIZ_MODEL
	// Statements enables local parsing of PDF bank statements. The source PDF
	// is never stored; a subscription summary is saved only after consent.
	Statements bool // ZIZ_STATEMENTS=on
	// Birthdays enables private birthday memory, gift ideas and flower-order
	// preparation. It stays opt-in because it stores relationship details.
	Birthdays bool // ZIZ_BIRTHDAYS=on
	// Gov enables private document-expiry reminders and official government
	// service guides. It stores no IIN, identity-document number or login data.
	Gov bool // ZIZ_GOV=on
	// Sites enables private mini-sites (invitations, business cards and menus)
	// and their public RSVP endpoint.
	Sites                 bool            // ZIZ_SITES=on
	SitesPerUser          int             // ZIZ_SITES_PER_USER, active sites per owner
	SitesUnlimitedHandles map[string]bool // ZIZ_SITES_UNLIMITED_HANDLES, comma-separated: no active-site cap for these owners
	// RecipeGallery enables the public, operator-moderated recipe catalog.
	RecipeGallery bool // ZIZ_RECIPE_GALLERY=on
	// CodeAgents enables code_agents/code_task and friends (задача 28):
	// handing coding tasks to Codex/Claude Code/Cursor via GitHub mention or
	// via their CLI on a Ziz Desktop computer. Needs the GitHub connector
	// (ZIZ_SECRET_KEY + ZIZ_PUBLIC_URL) for GitHub mode.
	CodeAgents bool // ZIZ_CODE_AGENTS=on
	// Watchers enables "следи за этим для меня" standing checks
	// (watch_create/watch_list/watch_cancel, internal/watch). Opt-in: it
	// polls third-party URLs in the background on the person's behalf.
	Watchers        bool // ZIZ_WATCHERS=on
	WatchersPerUser int  // ZIZ_WATCHERS_PER_USER, active watches per owner
	WatchExpiryDays int  // ZIZ_WATCH_EXPIRY_DAYS, auto-stop after this many days
	WatchMaxDay     int  // ZIZ_WATCH_MAX_DAY, notifications per watch per day

	// Elder enables «режим для старших» (задача 19): a simplified voice/text
	// persona for people in data/elders.json, deterministic anti-fraud and
	// emergency handling, and reports to their trusted helpers. Opt-in and
	// requires an explicit voice consent from the elder before it does
	// anything on her behalf — see docs/architecture/elder.md.
	Elder bool // ZIZ_ELDER=on
	// ElderCallsMaxDay caps outbound calls Ziz places TO one elder per day
	// (scheduled reminders + the consent call) — separate from
	// CallsUserMaxDay, which caps calls placed FOR a person, not TO them.
	ElderCallsMaxDay int // ZIZ_ELDER_CALLS_MAX_DAY, default 4

	// Helpers enables задача 24 — personal mini-helpers (meal tracker, gym
	// buddy, focus sprints, or a custom one) that check in on their own
	// schedule and show progress at a public /h/<slug> link.
	Helpers        bool // ZIZ_HELPERS=on
	HelpersPerUser int  // ZIZ_HELPERS_PER_USER, active helpers per owner, default 5
	HelpersMaxDay  int  // ZIZ_HELPERS_MAX_DAY, proactive check-ins per owner per day, default 6

	// GTasks and Classroom add two more incremental Google scopes on top of
	// the same OAuth client (задача 26): Google Tasks (read/write) and
	// Google Classroom (read-only — courses and coursework deadlines only).
	// GTasks is also implied by Classroom=on, since "что задали" naturally
	// comes with "добавь задачу" in the same conversation.
	GTasks    bool // ZIZ_GTASKS=on
	Classroom bool // ZIZ_CLASSROOM=on

	// Docs enables задача 30 — Ziz generates real .xlsx/.docx/.pptx files by
	// chat request (doc_create/doc_update), stores them per owner and serves
	// a download link from a random token (see internal/docstore).
	Docs        bool // ZIZ_DOCS=on
	DocsPerUser int  // ZIZ_DOCS_PER_USER, active documents per owner, default 20

	// DocTemplates enables задача 46 — computer_task's document_from_template:
	// read a template and a source file (e.g. a счёт на оплату) the person
	// named on their own computer, verify the source's numbers in code, and
	// write a new document in the template's structure — a Google Doc when
	// the owner's Google account allows it, a .docx on their Desktop otherwise.
	DocTemplates bool // ZIZ_DOC_TEMPLATES=on

	// DocsGen* configure задача 30b — doc_generate writes document content
	// through a dedicated model call (local Qwen first, cloud as a fallback)
	// instead of the main conversation model, so a chat turn that only wants
	// "a presentation about the Moon" does not spend the main model's tokens
	// writing eight slides of text itself.
	DocsGenModel   string        // ZIZ_DOCS_GEN_MODEL: local | cloud | auto (default auto)
	DocsGenTimeout time.Duration // ZIZ_DOCS_GEN_TIMEOUT, per local plan/fill call before falling back to cloud
	DocsFactcheck  bool          // ZIZ_DOCS_FACTCHECK=on: 1-2 web_search calls before planning a factual topic
	DocsImages     bool          // ZIZ_DOCS_IMAGES=on: Wikimedia Commons photos for pptx "image" slides

	// Research enables задача 34 — research_start plans subquestions, web-
	// searches and reads a few pages per subquestion, then delivers a .docx
	// report through задача 30's doc_create path (requires ZIZ_DOCS=on).
	Research         bool          // ZIZ_RESEARCH=on
	ResearchMaxPages int           // ZIZ_RESEARCH_MAX_PAGES, pages fetched per research, default 25
	ResearchTimeout  time.Duration // ZIZ_RESEARCH_TIMEOUT, overall deadline per research, default 300s

	// Stickers enables задача 37 — create_stickers generates a themed pack
	// (internal/imagegen) and delivers it as a real Telegram sticker set or,
	// on other channels, as PNG files. ImageProvider is the only backend
	// implemented so far; see docs/architecture/stickers.md for why.
	Stickers       bool   // ZIZ_STICKERS=on
	StickersPerDay int    // ZIZ_STICKERS_PER_DAY, packs per owner per day, default 2
	ImageProvider  string // ZIZ_IMAGE_PROVIDER: openai (only one implemented)
	ImageModel     string // ZIZ_IMAGE_MODEL, default gpt-image-1-mini

	// PhotoEdit enables задача 38 — remove/replace a photo's background,
	// improve quality, or add a code-drawn caption, through the same
	// ImageProvider/ImageModel as Stickers (images.edit, not generations).
	PhotoEdit       bool // ZIZ_PHOTO_EDIT=on
	PhotoEditPerDay int  // ZIZ_PHOTO_EDIT_PER_DAY, edits per owner per day, default 10

	// Flights enables задача 47 — flight_search over the Travelpayouts/
	// Aviasales Data API (cached prices only, never booking). FlightsToken
	// is required for the tool to even register; FlightsMarker is the
	// optional partner tracking id appended to outbound aviasales.kz links.
	Flights       bool   // ZIZ_FLIGHTS=on
	FlightsToken  string // ZIZ_FLIGHTS_TOKEN
	FlightsMarker string // ZIZ_FLIGHTS_MARKER, optional
}

// MCPServer is one MCP server Ziz connects to at startup for extra tools
// (e.g. web search). Token is optional — most keyless servers don't need one.
type MCPServer struct {
	Name  string
	URL   string
	Token string
}

var defaultBrowserDenyDomains = []string{
	"gov.kz", "egov.kz", "adilet.zan.kz",
	"kaspi.kz", "halykbank.kz", "homebank.kz", "jusan.kz", "forte.kz", "bcc.kz", "freedom.kz",
	"wildberries.kz", "ozon.kz", "market.yandex.kz",
}

// Load reads .env (if present) and then the process environment.
// Real environment variables win over values from .env.
func Load(envFile string) (*Config, error) {
	if err := loadDotEnv(envFile); err != nil {
		return nil, fmt.Errorf("read %s: %w", envFile, err)
	}

	home, _ := os.UserHomeDir()
	httpToken, err := resolveSecret(os.Getenv("ZIZ_HTTP_TOKEN"))
	if err != nil {
		return nil, fmt.Errorf("ZIZ_HTTP_TOKEN: %w", err)
	}
	c := &Config{
		ChatDB:    get("ZIZ_CHAT_DB", filepath.Join(home, "Library", "Messages", "chat.db")),
		DataDir:   get("ZIZ_DATA_DIR", "data"),
		HTTPAddr:  get("ZIZ_HTTP_ADDR", "127.0.0.1:8787"),
		HTTPToken: httpToken,
		Reasoning: get("ZIZ_REASONING", "low"),
	}
	if c.Reasoning == "off" {
		c.Reasoning = ""
	}

	anthropicKey, err := resolveSecret(os.Getenv("ANTHROPIC_API_KEY"))
	if err != nil {
		return nil, fmt.Errorf("ANTHROPIC_API_KEY: %w", err)
	}
	openaiKey, err := resolveSecret(os.Getenv("OPENAI_API_KEY"))
	if err != nil {
		return nil, fmt.Errorf("OPENAI_API_KEY: %w", err)
	}
	c.OpenAIKey = openaiKey
	c.STTModel = get("ZIZ_STT_MODEL", "gpt-4o-mini-transcribe")
	switch strings.ToLower(get("ZIZ_TTS", "on")) {
	case "", "on", "true", "1":
		c.TTS = openaiKey != ""
	case "off", "false", "0":
		c.TTS = false
	default:
		return nil, errors.New("ZIZ_TTS must be on or off")
	}
	c.TTSVoice = get("ZIZ_TTS_VOICE", "alloy")
	if c.TTSSpeed, err = strconv.ParseFloat(get("ZIZ_TTS_SPEED", "1.0"), 64); err != nil || c.TTSSpeed < 0.25 || c.TTSSpeed > 4 {
		return nil, errors.New("ZIZ_TTS_SPEED must be between 0.25 and 4")
	}
	if c.TelegramToken, err = resolveSecret(os.Getenv("TELEGRAM_BOT_TOKEN")); err != nil {
		return nil, fmt.Errorf("TELEGRAM_BOT_TOKEN: %w", err)
	}

	// Provider: explicit ZIZ_PROVIDER, otherwise whichever key is present (Anthropic first).
	c.Provider = strings.ToLower(get("ZIZ_PROVIDER", ""))
	if c.Provider == "" {
		c.Provider = ProviderAnthropic
		if anthropicKey == "" && openaiKey != "" {
			c.Provider = ProviderOpenAI
		}
	}
	switch c.Provider {
	case ProviderAnthropic:
		c.APIKey, c.Model = anthropicKey, get("ZIZ_MODEL", "claude-sonnet-5-5")
	case ProviderOpenAI:
		c.APIKey, c.Model = openaiKey, get("ZIZ_MODEL", "gpt-6-luna")
	default:
		return nil, fmt.Errorf("ZIZ_PROVIDER must be %q or %q", ProviderAnthropic, ProviderOpenAI)
	}
	if c.APIKey == "" {
		return nil, errors.New("no API key: set OPENAI_API_KEY or ANTHROPIC_API_KEY in .env")
	}

	// Channels: ZIZ_CHANNEL=telegram | imessage | whatsapp, or several joined with commas.
	// Default: Telegram if a bot token is set, otherwise iMessage.
	def := ChannelIMessage
	if c.TelegramToken != "" {
		def = ChannelTelegram
	}
	for ch := range strings.SplitSeq(strings.ToLower(get("ZIZ_CHANNEL", def)), ",") {
		switch ch = strings.TrimSpace(ch); ch {
		case ChannelTelegram, ChannelIMessage, ChannelWhatsApp:
			if !slices.Contains(c.Channels, ch) {
				c.Channels = append(c.Channels, ch)
			}
		case "":
		default:
			return nil, fmt.Errorf("ZIZ_CHANNEL: unknown channel %q (telegram | imessage | whatsapp)", ch)
		}
	}
	if c.Has(ChannelTelegram) && c.TelegramToken == "" {
		return nil, errors.New("ZIZ_CHANNEL includes telegram but TELEGRAM_BOT_TOKEN is empty (get one from @BotFather)")
	}

	c.LocalURL = strings.TrimRight(get("ZIZ_LOCAL_URL", ""), "/")
	c.LocalModel = get("ZIZ_LOCAL_MODEL", "")
	if c.LocalKey, err = resolveSecret(os.Getenv("ZIZ_LOCAL_KEY")); err != nil {
		return nil, fmt.Errorf("ZIZ_LOCAL_KEY: %w", err)
	}
	switch strings.ToLower(get("ZIZ_LOCAL_THINK", "")) {
	case "off", "false", "0":
		c.LocalNoThink = true
	case "on", "true", "1":
	default:
		c.LocalNoThink = defaultLocalNoThink(c.LocalModel)
	}
	if c.LocalTimeout, err = time.ParseDuration(get("ZIZ_LOCAL_TIMEOUT", "40s")); err != nil {
		return nil, fmt.Errorf("ZIZ_LOCAL_TIMEOUT: %w", err)
	}
	if c.LocalMaxSteps, err = strconv.Atoi(get("ZIZ_LOCAL_MAX_STEPS", "4")); err != nil {
		return nil, fmt.Errorf("ZIZ_LOCAL_MAX_STEPS: %w", err)
	}
	if c.LocalMaxInput, err = strconv.Atoi(get("ZIZ_LOCAL_MAX_INPUT", "700")); err != nil {
		return nil, fmt.Errorf("ZIZ_LOCAL_MAX_INPUT: %w", err)
	}
	c.Router = strings.ToLower(get("ZIZ_ROUTER", "local-first"))
	switch c.Router {
	case "local-first", "cloud", "local":
	default:
		return nil, fmt.Errorf("ZIZ_ROUTER must be local-first, cloud or local")
	}
	if c.LocalURL == "" || c.LocalModel == "" {
		c.Router = "cloud" // no local model configured
	}

	if c.TwoGISKey, err = resolveSecret(os.Getenv("ZIZ_2GIS_KEY")); err != nil {
		return nil, fmt.Errorf("ZIZ_2GIS_KEY: %w", err)
	}
	c.Outreach = strings.ToLower(get("ZIZ_OUTREACH", "test"))
	switch c.Outreach {
	case "off", "test", "live":
	default:
		return nil, fmt.Errorf("ZIZ_OUTREACH must be off, test or live")
	}
	c.OutreachTestTo = NormalizeHandle(get("ZIZ_OUTREACH_TEST_TO", ""))
	if c.OutreachTimeout, err = time.ParseDuration(get("ZIZ_OUTREACH_TIMEOUT", "15m")); err != nil {
		return nil, fmt.Errorf("ZIZ_OUTREACH_TIMEOUT: %w", err)
	}
	switch strings.ToLower(get("ZIZ_RFQ", "off")) {
	case "", "off", "false", "0":
		c.RFQ = false
	case "on", "true", "1":
		c.RFQ = true
	default:
		return nil, errors.New("ZIZ_RFQ must be on or off")
	}
	if c.RFQTimeout, err = time.ParseDuration(get("ZIZ_RFQ_TIMEOUT", "3h")); err != nil || c.RFQTimeout <= 0 {
		return nil, errors.New("ZIZ_RFQ_TIMEOUT: укажи положительную длительность, например 3h")
	}
	switch strings.ToLower(get("ZIZ_PHOTOS", "off")) {
	case "", "off", "false", "0":
		c.Photos = false
	case "on", "true", "1":
		c.Photos = true
	default:
		return nil, errors.New("ZIZ_PHOTOS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_PHOTO_SHOP", "off")) {
	case "", "off", "false", "0":
		c.PhotoShop = false
	case "on", "true", "1":
		c.PhotoShop = true
	default:
		return nil, errors.New("ZIZ_PHOTO_SHOP must be on or off")
	}
	// Bank-statement PDFs are parsed locally and only on an explicit opt-in.
	switch strings.ToLower(get("ZIZ_STATEMENTS", "off")) {
	case "", "off", "false", "0":
		c.Statements = false
	case "on", "true", "1":
		c.Statements = true
	default:
		return nil, errors.New("ZIZ_STATEMENTS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_BIRTHDAYS", "off")) {
	case "", "off", "false", "0":
		c.Birthdays = false
	case "on", "true", "1":
		c.Birthdays = true
	default:
		return nil, errors.New("ZIZ_BIRTHDAYS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_GOV", "off")) {
	case "", "off", "false", "0":
		c.Gov = false
	case "on", "true", "1":
		c.Gov = true
	default:
		return nil, errors.New("ZIZ_GOV must be on or off")
	}
	switch strings.ToLower(get("ZIZ_SITES", "off")) {
	case "", "off", "false", "0":
		c.Sites = false
	case "on", "true", "1":
		c.Sites = true
	default:
		return nil, errors.New("ZIZ_SITES must be on or off")
	}
	switch strings.ToLower(get("ZIZ_RECIPE_GALLERY", "off")) {
	case "", "off", "false", "0":
		c.RecipeGallery = false
	case "on", "true", "1":
		c.RecipeGallery = true
	default:
		return nil, errors.New("ZIZ_RECIPE_GALLERY must be on or off")
	}
	switch strings.ToLower(get("ZIZ_CODE_AGENTS", "off")) {
	case "", "off", "false", "0":
		c.CodeAgents = false
	case "on", "true", "1":
		c.CodeAgents = true
	default:
		return nil, errors.New("ZIZ_CODE_AGENTS must be on or off")
	}
	if c.SitesPerUser, err = strconv.Atoi(get("ZIZ_SITES_PER_USER", "3")); err != nil || c.SitesPerUser < 1 {
		return nil, errors.New("ZIZ_SITES_PER_USER must be a positive integer")
	}
	c.SitesUnlimitedHandles = map[string]bool{}
	for h := range strings.SplitSeq(os.Getenv("ZIZ_SITES_UNLIMITED_HANDLES"), ",") {
		if h = NormalizeHandle(h); h != "" {
			c.SitesUnlimitedHandles[h] = true
		}
	}
	switch strings.ToLower(get("ZIZ_WATCHERS", "off")) {
	case "", "off", "false", "0":
		c.Watchers = false
	case "on", "true", "1":
		c.Watchers = true
	default:
		return nil, errors.New("ZIZ_WATCHERS must be on or off")
	}
	if c.WatchersPerUser, err = strconv.Atoi(get("ZIZ_WATCHERS_PER_USER", "5")); err != nil || c.WatchersPerUser < 1 {
		return nil, errors.New("ZIZ_WATCHERS_PER_USER must be a positive integer")
	}
	if c.WatchExpiryDays, err = strconv.Atoi(get("ZIZ_WATCH_EXPIRY_DAYS", "14")); err != nil || c.WatchExpiryDays < 1 {
		return nil, errors.New("ZIZ_WATCH_EXPIRY_DAYS must be a positive integer")
	}
	if c.WatchMaxDay, err = strconv.Atoi(get("ZIZ_WATCH_MAX_DAY", "10")); err != nil || c.WatchMaxDay < 1 {
		return nil, errors.New("ZIZ_WATCH_MAX_DAY must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_ELDER", "off")) {
	case "", "off", "false", "0":
		c.Elder = false
	case "on", "true", "1":
		c.Elder = true
	default:
		return nil, errors.New("ZIZ_ELDER must be on or off")
	}
	if c.ElderCallsMaxDay, err = strconv.Atoi(get("ZIZ_ELDER_CALLS_MAX_DAY", "4")); err != nil || c.ElderCallsMaxDay < 1 {
		return nil, errors.New("ZIZ_ELDER_CALLS_MAX_DAY must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_HELPERS", "off")) {
	case "", "off", "false", "0":
		c.Helpers = false
	case "on", "true", "1":
		c.Helpers = true
	default:
		return nil, errors.New("ZIZ_HELPERS must be on or off")
	}
	if c.HelpersPerUser, err = strconv.Atoi(get("ZIZ_HELPERS_PER_USER", "5")); err != nil || c.HelpersPerUser < 1 {
		return nil, errors.New("ZIZ_HELPERS_PER_USER must be a positive integer")
	}
	if c.HelpersMaxDay, err = strconv.Atoi(get("ZIZ_HELPERS_MAX_DAY", "6")); err != nil || c.HelpersMaxDay < 1 {
		return nil, errors.New("ZIZ_HELPERS_MAX_DAY must be a positive integer")
	}
	c.PhotoModel = get("ZIZ_PHOTO_MODEL", c.Model)

	c.Calls = strings.ToLower(get("ZIZ_CALLS", "test"))
	switch c.Calls {
	case "off", "test", "live":
	default:
		return nil, fmt.Errorf("ZIZ_CALLS must be off, test or live")
	}
	c.SIPServer = get("ZIZ_SIP_SERVER", "pbx.zadarma.com")
	c.SIPUser = get("ZIZ_SIP_USER", "")
	if c.SIPPassword, err = resolveSecret(os.Getenv("ZIZ_SIP_PASSWORD")); err != nil {
		return nil, fmt.Errorf("ZIZ_SIP_PASSWORD: %w", err)
	}
	c.CallerID = get("ZIZ_CALLER_ID", "")
	c.STUN = get("ZIZ_STUN", "stun.l.google.com:19302")
	if strings.EqualFold(c.STUN, "off") {
		c.STUN = ""
	}
	c.VoiceModel = get("ZIZ_VOICE_MODEL", "gpt-realtime-2.1")
	c.Voice = get("ZIZ_VOICE", "marin")
	c.DialFormat = get("ZIZ_DIAL_FORMAT", "8")
	if c.CallMax, err = time.ParseDuration(get("ZIZ_CALL_MAX", "5m")); err != nil {
		return nil, fmt.Errorf("ZIZ_CALL_MAX: %w", err)
	}
	if c.CallsUserMaxDay, err = strconv.Atoi(get("ZIZ_CALLS_USER_MAX_DAY", "5")); err != nil {
		return nil, fmt.Errorf("ZIZ_CALLS_USER_MAX_DAY: %w", err)
	}
	if c.HoldMax, err = time.ParseDuration(get("ZIZ_HOLD_MAX", "60m")); err != nil {
		return nil, fmt.Errorf("ZIZ_HOLD_MAX: %w", err)
	}
	if c.HoldPerDay, err = strconv.Atoi(get("ZIZ_HOLD_PER_DAY", "3")); err != nil {
		return nil, fmt.Errorf("ZIZ_HOLD_PER_DAY: %w", err)
	}
	for _, n := range strings.Split(get("ZIZ_HOLD_ALLOW", ""), ",") {
		if n = strings.TrimSpace(n); n != "" {
			c.HoldAllow = append(c.HoldAllow, n)
		}
	}
	c.DesktopAddr = get("ZIZ_DESKTOP_ADDR", "")
	c.DesktopURL = strings.TrimRight(get("ZIZ_DESKTOP_URL", ""), "/")
	if c.DesktopURL == "" && c.DesktopAddr != "" && !strings.HasPrefix(c.DesktopAddr, "0.0.0.0") && !strings.HasPrefix(c.DesktopAddr, ":") {
		c.DesktopURL = "http://" + c.DesktopAddr
	}
	if c.DesktopToken, err = resolveSecret(os.Getenv("ZIZ_DESKTOP_TOKEN")); err != nil {
		return nil, fmt.Errorf("ZIZ_DESKTOP_TOKEN: %w", err)
	}
	switch strings.ToLower(get("ZIZ_IMESSAGE", "off")) {
	case "", "off", "false", "0":
		c.IMessage = false
	case "on", "true", "1":
		c.IMessage = true
	default:
		return nil, errors.New("ZIZ_IMESSAGE must be on or off")
	}
	if c.IMessage {
		if !c.Has(ChannelIMessage) {
			return nil, errors.New("ZIZ_IMESSAGE=on requires ZIZ_CHANNEL to include imessage")
		}
		c.IMessageAddr = strings.TrimSpace(get("ZIZ_IMESSAGE_ADDR", ""))
		if c.IMessageAddr == "" {
			return nil, errors.New("ZIZ_IMESSAGE=on requires ZIZ_IMESSAGE_ADDR (a Tailscale listener such as 100.x.x.x:8789)")
		}
		token, tokenErr := resolveSecret(os.Getenv("ZIZ_IMESSAGE_RELAY_TOKEN"))
		if tokenErr != nil {
			return nil, fmt.Errorf("ZIZ_IMESSAGE_RELAY_TOKEN: %w", tokenErr)
		}
		if len(token) < 32 {
			return nil, errors.New("ZIZ_IMESSAGE_RELAY_TOKEN: use a random secret of at least 32 characters")
		}
		c.IMessageRelayTokenHash = sha256.Sum256([]byte(token))
	}
	if c.IMessageRelayAlertAfter, err = time.ParseDuration(get("ZIZ_IMESSAGE_RELAY_ALERT_AFTER", "5m")); err != nil || c.IMessageRelayAlertAfter <= 0 {
		return nil, errors.New("ZIZ_IMESSAGE_RELAY_ALERT_AFTER: укажи положительную duration, например 5m")
	}
	if c.IMessageRelayAlertRepeat, err = time.ParseDuration(get("ZIZ_IMESSAGE_RELAY_ALERT_REPEAT", "2h")); err != nil || c.IMessageRelayAlertRepeat <= 0 {
		return nil, errors.New("ZIZ_IMESSAGE_RELAY_ALERT_REPEAT: укажи положительную duration, например 2h")
	}
	c.DesktopOwner = NormalizeHandle(get("ZIZ_DESKTOP_OWNER", ""))
	c.ComputerModel = get("ZIZ_COMPUTER_MODEL", "gpt-6.1-sol")
	if c.DesktopSnapshotMaxNodes, err = strconv.Atoi(get("ZIZ_DESKTOP_SNAPSHOT_MAX_NODES", "300")); err != nil || c.DesktopSnapshotMaxNodes < 1 {
		return nil, errors.New("ZIZ_DESKTOP_SNAPSHOT_MAX_NODES must be a positive integer")
	}
	c.BrowserBin = get("ZIZ_BROWSER_BIN", "google-chrome-stable")
	if c.BrowserMax, err = strconv.Atoi(get("ZIZ_BROWSER_MAX", "2")); err != nil || c.BrowserMax < 1 {
		return nil, errors.New("ZIZ_BROWSER_MAX: укажи целое число не меньше 1")
	}
	switch strings.ToLower(get("ZIZ_BROWSERBASE", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Browserbase = true
	default:
		return nil, errors.New("ZIZ_BROWSERBASE must be on or off")
	}
	if c.BrowserMaxSteps, err = strconv.Atoi(get("ZIZ_BROWSER_MAX_STEPS", "12")); err != nil || c.BrowserMaxSteps < 1 {
		return nil, errors.New("ZIZ_BROWSER_MAX_STEPS: укажи целое число не меньше 1")
	}
	if c.BrowserDailySessions, err = strconv.Atoi(get("ZIZ_BROWSER_DAILY_SESSIONS", "3")); err != nil || c.BrowserDailySessions < 1 {
		return nil, errors.New("ZIZ_BROWSER_DAILY_SESSIONS: укажи целое число не меньше 1")
	}
	c.BrowserDenyDomains = append([]string(nil), defaultBrowserDenyDomains...)
	for domain := range strings.SplitSeq(get("ZIZ_BROWSER_DENY_DOMAINS", ""), ",") {
		domain = strings.Trim(strings.ToLower(strings.TrimSpace(domain)), ".")
		if domain == "" || strings.ContainsAny(domain, "/:@") {
			if domain == "" {
				continue
			}
			return nil, errors.New("ZIZ_BROWSER_DENY_DOMAINS: укажи домены через запятую, без URL")
		}
		c.BrowserDenyDomains = append(c.BrowserDenyDomains, domain)
	}
	c.DesktopOpen = !strings.EqualFold(get("ZIZ_DESKTOP_REGISTER", "open"), "closed")
	visionDefault := ""
	if c.Provider == "openai" {
		visionDefault = c.Model
	}
	c.VisionModel = get("ZIZ_VISION_MODEL", visionDefault)
	if c.DesktopToken != "" && len(c.DesktopToken) < 16 {
		return nil, fmt.Errorf("ZIZ_DESKTOP_TOKEN: нужен длинный секрет (от 16 символов)")
	}
	if c.ZadarmaKey, err = resolveSecret(os.Getenv("ZIZ_ZADARMA_KEY")); err != nil {
		return nil, fmt.Errorf("ZIZ_ZADARMA_KEY: %w", err)
	}
	if c.ZadarmaSecret, err = resolveSecret(os.Getenv("ZIZ_ZADARMA_SECRET")); err != nil {
		return nil, fmt.Errorf("ZIZ_ZADARMA_SECRET: %w", err)
	}

	if c.PollInterval, err = time.ParseDuration(get("ZIZ_POLL_INTERVAL", "1s")); err != nil {
		return nil, fmt.Errorf("ZIZ_POLL_INTERVAL: %w", err)
	}
	if c.Location, err = time.LoadLocation(get("ZIZ_TZ", "Asia/Almaty")); err != nil {
		return nil, fmt.Errorf("ZIZ_TZ: %w", err)
	}
	if c.DefaultCity, err = strconv.Atoi(get("ZIZ_DEFAULT_CITY", "1")); err != nil {
		return nil, fmt.Errorf("ZIZ_DEFAULT_CITY: %w", err)
	}

	c.AllowedHandles = map[string]bool{}
	for h := range strings.SplitSeq(os.Getenv("ZIZ_ALLOWED_HANDLES"), ",") {
		if h = NormalizeHandle(h); h != "" {
			c.AllowedHandles[h] = true
		}
	}
	c.Access = strings.ToLower(strings.TrimSpace(get("ZIZ_ACCESS", "allowlist")))
	switch c.Access {
	case "allowlist", "invite", "open":
	default:
		return nil, errors.New("ZIZ_ACCESS must be allowlist, invite, or open")
	}
	if c.NewUsersPerDay, err = strconv.Atoi(get("ZIZ_NEW_USERS_PER_DAY", "10")); err != nil || c.NewUsersPerDay < 0 {
		return nil, errors.New("ZIZ_NEW_USERS_PER_DAY must be a non-negative integer")
	}
	if c.InvitesPerUser, err = strconv.Atoi(get("ZIZ_INVITES_PER_USER", "0")); err != nil || c.InvitesPerUser < 0 {
		return nil, errors.New("ZIZ_INVITES_PER_USER must be a non-negative integer")
	}
	// PrivacyURL is resolved against PublicURL further down (ZIZ_PUBLIC_URL
	// is parsed later in Load): an empty ZIZ_PRIVACY_URL must become a full
	// "https://.../privacy" address, never the bare "/privacy" it used to
	// default to — Telegram renders a message that starts with "/" as a
	// bot command, not a link.
	c.PrivacyURL = strings.TrimSpace(get("ZIZ_PRIVACY_URL", ""))
	c.PrivacyVersion = strings.TrimSpace(get("ZIZ_PRIVACY_VERSION", "v1"))
	if c.PrivacyVersion == "" {
		return nil, errors.New("ZIZ_PRIVACY_VERSION must not be empty")
	}
	c.OperatorChat = strings.TrimSpace(get("ZIZ_OPERATOR_CHAT", ""))
	if c.OperatorChat != "" && !strings.HasPrefix(c.OperatorChat, "tg:") {
		c.OperatorChat = "tg:" + c.OperatorChat
	}
	c.Operators = map[string]string{}
	for entry := range strings.SplitSeq(get("ZIZ_OPERATORS", ""), ",") {
		handle, name, _ := strings.Cut(strings.TrimSpace(entry), "=")
		if handle = NormalizeHandle(handle); handle != "" {
			// Keep old handle-only configuration working without ever exposing
			// the internal transport identifier to the person in the chat.
			c.Operators[handle] = strings.TrimSpace(name)
		}
	}
	switch strings.ToLower(get("ZIZ_USAGE", "off")) {
	case "", "off", "false", "0":
		c.Usage = false
	case "on", "true", "1":
		c.Usage = true
	default:
		return nil, errors.New("ZIZ_USAGE must be on or off")
	}
	c.UsageDailyReport = strings.TrimSpace(get("ZIZ_USAGE_DAILY_REPORT", "off"))
	if c.UsageDailyReport == "" {
		c.UsageDailyReport = "off"
	}
	if !strings.EqualFold(c.UsageDailyReport, "off") {
		if _, err := time.Parse("15:04", c.UsageDailyReport); err != nil {
			return nil, errors.New("ZIZ_USAGE_DAILY_REPORT must be off or HH:MM")
		}
	}
	if c.UsageDailyLimitUSD, err = strconv.ParseFloat(get("ZIZ_USAGE_DAILY_LIMIT_USD", "0"), 64); err != nil || c.UsageDailyLimitUSD < 0 {
		return nil, errors.New("ZIZ_USAGE_DAILY_LIMIT_USD must be a non-negative number")
	}
	c.Groups = strings.ToLower(get("ZIZ_GROUPS", "off"))
	switch c.Groups {
	case "off", "test", "live":
	default:
		return nil, fmt.Errorf("ZIZ_GROUPS must be off, test or live")
	}
	c.GroupAllow = map[string]bool{}
	for h := range strings.SplitSeq(get("ZIZ_GROUP_ALLOW", ""), ",") {
		if h = NormalizeHandle(h); h != "" {
			c.GroupAllow[h] = true
		}
	}
	if c.GroupMaxDay, err = strconv.Atoi(get("ZIZ_GROUP_MAX_DAY", "100")); err != nil || c.GroupMaxDay < 1 {
		return nil, errors.New("ZIZ_GROUP_MAX_DAY: укажи целое число не меньше 1")
	}
	switch strings.ToLower(get("ZIZ_GROUP_CATCHUP", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.GroupCatchup = true
	default:
		return nil, errors.New("ZIZ_GROUP_CATCHUP must be on or off")
	}
	if c.GroupHistoryHours, err = strconv.Atoi(get("ZIZ_GROUP_HISTORY_HOURS", "48")); err != nil || c.GroupHistoryHours < 1 || c.GroupHistoryHours > 48 {
		return nil, errors.New("ZIZ_GROUP_HISTORY_HOURS: укажи целое число от 1 до 48")
	}
	if c.GroupCatchup && c.Groups == "off" {
		return nil, errors.New("ZIZ_GROUP_CATCHUP включён, но ZIZ_GROUPS=off")
	}
	switch strings.ToLower(get("ZIZ_IMESSAGE_GROUPS", "off")) {
	case "", "off", "false", "0":
		c.IMessageGroups = false
	case "on", "true", "1":
		c.IMessageGroups = true
	default:
		return nil, errors.New("ZIZ_IMESSAGE_GROUPS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_TG_WIDGETS", "off")) {
	case "", "off", "false", "0":
		c.TGWidgets = false
	case "on", "true", "1":
		c.TGWidgets = true
	default:
		return nil, errors.New("ZIZ_TG_WIDGETS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_BUTTONS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Buttons = true
	default:
		return nil, errors.New("ZIZ_BUTTONS must be on or off")
	}
	switch strings.ToLower(get("ZIZ_TG_BUSINESS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.TGBusiness = true
	default:
		return nil, errors.New("ZIZ_TG_BUSINESS must be on or off")
	}
	if c.TGBusinessTTLDays, err = strconv.Atoi(get("ZIZ_TG_BUSINESS_TTL_DAYS", "7")); err != nil || c.TGBusinessTTLDays < 1 {
		return nil, errors.New("ZIZ_TG_BUSINESS_TTL_DAYS must be a positive integer")
	}
	if c.TGBusiness && !c.Has(ChannelTelegram) {
		return nil, errors.New("ZIZ_TG_BUSINESS включён, но ZIZ_CHANNEL не содержит telegram")
	}
	c.TGBusinessTestTo = strings.TrimSpace(get("ZIZ_TG_BUSINESS_TEST_TO", ""))
	if c.TGBusinessTestTo != "" {
		id, ok := strings.CutPrefix(c.TGBusinessTestTo, "tg:")
		if !ok {
			return nil, errors.New("ZIZ_TG_BUSINESS_TEST_TO должен быть tg:<chat_id>")
		}
		if chatID, parseErr := strconv.ParseInt(id, 10, 64); parseErr != nil || chatID == 0 {
			return nil, errors.New("ZIZ_TG_BUSINESS_TEST_TO должен содержать числовой chat_id")
		}
	}
	// Long-term memory is separate from the short state.json history and is
	// deliberately opt-in: it contains personal conversation content.
	switch strings.ToLower(get("ZIZ_MEMORY", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Memory = true
	default:
		return nil, errors.New("ZIZ_MEMORY must be on or off")
	}
	if c.MemoryRetentionDays, err = strconv.Atoi(get("ZIZ_MEMORY_RETENTION_DAYS", "365")); err != nil || c.MemoryRetentionDays < 1 {
		return nil, errors.New("ZIZ_MEMORY_RETENTION_DAYS must be a positive integer")
	}
	c.MemoryEmbeddings = strings.ToLower(get("ZIZ_MEMORY_EMBEDDINGS", "ollama"))
	switch c.MemoryEmbeddings {
	case "ollama", "openai":
	default:
		return nil, errors.New("ZIZ_MEMORY_EMBEDDINGS must be ollama or openai")
	}
	c.MemoryOpenAIModel = get("ZIZ_MEMORY_OPENAI_MODEL", "text-embedding-3-small")
	c.MemoryOllamaURL = strings.TrimRight(get("ZIZ_MEMORY_OLLAMA_URL", "http://127.0.0.1:11434"), "/")
	c.MemoryOllamaModel = get("ZIZ_MEMORY_OLLAMA_MODEL", "bge-m3")

	for entry := range strings.SplitSeq(os.Getenv("ZIZ_MCP_SERVERS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		name, url, ok := strings.Cut(entry, "=")
		name, url = strings.TrimSpace(name), strings.TrimSpace(url)
		if !ok || name == "" || url == "" {
			return nil, fmt.Errorf("ZIZ_MCP_SERVERS: bad entry %q, want name=url", entry)
		}
		envName := strings.ToUpper(name)
		tokenValue := os.Getenv("ZIZ_MCP_" + envName + "_TOKEN")
		if strings.EqualFold(name, "search") {
			if apiKey := os.Getenv("ZIZ_MCP_SEARCH_API_KEY"); apiKey != "" {
				tokenValue = apiKey
			}
		}
		if strings.EqualFold(name, "browser") {
			if apiKey := os.Getenv("ZIZ_MCP_BROWSER_API_KEY"); apiKey != "" {
				tokenValue = apiKey
			}
		}
		token, err := resolveSecret(tokenValue)
		if err != nil {
			return nil, fmt.Errorf("ZIZ_MCP_%s_TOKEN: %w", envName, err)
		}
		server := MCPServer{Name: name, URL: url, Token: token}
		if strings.EqualFold(name, "browser") {
			c.BrowserMCP = server
			continue // browser is policy-wrapped, never a generic LLM MCP tool
		}
		c.MCPServers = append(c.MCPServers, server)
	}
	if c.Browserbase {
		if c.BrowserMCP.URL == "" {
			key, keyErr := resolveSecret(os.Getenv("ZIZ_MCP_BROWSER_API_KEY"))
			if keyErr != nil {
				return nil, fmt.Errorf("ZIZ_MCP_BROWSER_API_KEY: %w", keyErr)
			}
			c.BrowserMCP = MCPServer{Name: "browser", URL: "https://mcp.browserbase.com/mcp", Token: key}
		}
		if c.BrowserMCP.Token == "" {
			return nil, errors.New("ZIZ_BROWSERBASE=on requires ZIZ_MCP_BROWSER_API_KEY")
		}
		c.BrowserMCP.Name = "browser"
	}

	c.PublicAddr = get("ZIZ_PUBLIC_ADDR", "127.0.0.1:8790")
	c.PublicURL = strings.TrimRight(get("ZIZ_PUBLIC_URL", ""), "/")
	if (c.Sites || c.RecipeGallery || c.Helpers) && c.PublicURL == "" {
		return nil, errors.New("ZIZ_SITES, ZIZ_RECIPE_GALLERY или ZIZ_HELPERS включён, но нет ZIZ_PUBLIC_URL (нужна публичная ссылка)")
	}
	if c.PrivacyURL == "" {
		if c.PublicURL != "" {
			c.PrivacyURL = c.PublicURL + "/privacy"
		} else {
			// No public host configured at all (local dev/CLI) — there is
			// nothing to build a full URL from. The bare path is only ever
			// relayed to a real messenger when ZIZ_PUBLIC_URL is also set,
			// so this fallback never reaches a chat as a bot command.
			c.PrivacyURL = "/privacy"
		}
	}

	secretKeyRaw, err := resolveSecret(os.Getenv("ZIZ_SECRET_KEY"))
	if err != nil {
		return nil, fmt.Errorf("ZIZ_SECRET_KEY: %w", err)
	}
	if c.SecretKey, err = crypt.ParseKey(secretKeyRaw); err != nil {
		return nil, fmt.Errorf("ZIZ_SECRET_KEY: %w (сгенерируй: openssl rand -base64 32)", err)
	}
	if c.GroupCatchup && len(c.SecretKey) == 0 {
		return nil, errors.New("ZIZ_GROUP_CATCHUP=on требует ZIZ_SECRET_KEY для шифрования истории")
	}
	if c.Memory && len(c.SecretKey) == 0 {
		return nil, errors.New("ZIZ_MEMORY=on требует ZIZ_SECRET_KEY для шифрования личной памяти")
	}
	if c.Memory && c.MemoryEmbeddings == "openai" && c.OpenAIKey == "" {
		return nil, errors.New("ZIZ_MEMORY_EMBEDDINGS=openai требует OPENAI_API_KEY")
	}

	if c.GoogleClientID, err = resolveSecret(os.Getenv("ZIZ_GOOGLE_CLIENT_ID")); err != nil {
		return nil, fmt.Errorf("ZIZ_GOOGLE_CLIENT_ID: %w", err)
	}
	if c.GoogleClientSecret, err = resolveSecret(os.Getenv("ZIZ_GOOGLE_CLIENT_SECRET")); err != nil {
		return nil, fmt.Errorf("ZIZ_GOOGLE_CLIENT_SECRET: %w", err)
	}
	if c.GoogleClientID != "" {
		if c.PublicURL == "" {
			return nil, errors.New("ZIZ_GOOGLE_CLIENT_ID задан, но нет ZIZ_PUBLIC_URL (нужен для /oauth/google/callback, см. docs/tasks/00-public-url.md)")
		}
		if len(c.SecretKey) == 0 {
			return nil, errors.New("ZIZ_GOOGLE_CLIENT_ID задан, но нет ZIZ_SECRET_KEY (нужен для шифрования токенов)")
		}
	}
	if c.MailPoll, err = time.ParseDuration(get("ZIZ_MAIL_POLL", "5m")); err != nil {
		return nil, fmt.Errorf("ZIZ_MAIL_POLL: %w", err)
	}
	c.MailTestTo = strings.TrimSpace(get("ZIZ_MAIL_TEST_TO", ""))
	if c.MailNotifyLimit, err = strconv.Atoi(get("ZIZ_MAIL_NOTIFY_LIMIT", "5")); err != nil {
		return nil, fmt.Errorf("ZIZ_MAIL_NOTIFY_LIMIT: %w", err)
	}
	switch strings.ToLower(get("ZIZ_CLASSROOM", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Classroom = true
	default:
		return nil, errors.New("ZIZ_CLASSROOM must be on or off")
	}
	switch strings.ToLower(get("ZIZ_GTASKS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.GTasks = true
	default:
		return nil, errors.New("ZIZ_GTASKS must be on or off")
	}
	c.GTasks = c.GTasks || c.Classroom
	if (c.GTasks || c.Classroom) && c.GoogleClientID == "" {
		return nil, errors.New("ZIZ_GTASKS или ZIZ_CLASSROOM включён, но нет ZIZ_GOOGLE_CLIENT_ID")
	}
	switch strings.ToLower(get("ZIZ_DOCS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Docs = true
	default:
		return nil, errors.New("ZIZ_DOCS must be on or off")
	}
	if c.DocsPerUser, err = strconv.Atoi(get("ZIZ_DOCS_PER_USER", "20")); err != nil || c.DocsPerUser < 1 {
		return nil, errors.New("ZIZ_DOCS_PER_USER must be a positive integer")
	}
	switch strings.ToLower(get("ZIZ_DOC_TEMPLATES", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.DocTemplates = true
	default:
		return nil, errors.New("ZIZ_DOC_TEMPLATES must be on or off")
	}
	if c.Docs && c.PublicURL == "" {
		return nil, errors.New("ZIZ_DOCS включён, но нет ZIZ_PUBLIC_URL (нужна публичная ссылка для скачивания)")
	}
	c.DocsGenModel = strings.ToLower(get("ZIZ_DOCS_GEN_MODEL", "auto"))
	switch c.DocsGenModel {
	case "local", "cloud", "auto":
	default:
		return nil, errors.New("ZIZ_DOCS_GEN_MODEL must be local, cloud or auto")
	}
	if c.DocsGenTimeout, err = time.ParseDuration(get("ZIZ_DOCS_GEN_TIMEOUT", "60s")); err != nil {
		return nil, fmt.Errorf("ZIZ_DOCS_GEN_TIMEOUT: %w", err)
	}
	switch strings.ToLower(get("ZIZ_DOCS_FACTCHECK", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.DocsFactcheck = true
	default:
		return nil, errors.New("ZIZ_DOCS_FACTCHECK must be on or off")
	}
	switch strings.ToLower(get("ZIZ_DOCS_IMAGES", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.DocsImages = true
	default:
		return nil, errors.New("ZIZ_DOCS_IMAGES must be on or off")
	}
	switch strings.ToLower(get("ZIZ_RESEARCH", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Research = true
	default:
		return nil, errors.New("ZIZ_RESEARCH must be on or off")
	}
	if c.ResearchMaxPages, err = strconv.Atoi(get("ZIZ_RESEARCH_MAX_PAGES", "25")); err != nil || c.ResearchMaxPages < 1 {
		return nil, errors.New("ZIZ_RESEARCH_MAX_PAGES: укажи целое число не меньше 1")
	}
	if c.ResearchTimeout, err = time.ParseDuration(get("ZIZ_RESEARCH_TIMEOUT", "300s")); err != nil || c.ResearchTimeout <= 0 {
		return nil, errors.New("ZIZ_RESEARCH_TIMEOUT: укажи положительную длительность, например 300s")
	}
	if c.Research && !c.Docs {
		return nil, errors.New("ZIZ_RESEARCH включён, но ZIZ_DOCS выключен (отчёт доставляется через doc_create)")
	}
	switch strings.ToLower(get("ZIZ_STICKERS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Stickers = true
	default:
		return nil, errors.New("ZIZ_STICKERS must be on or off")
	}
	if c.StickersPerDay, err = strconv.Atoi(get("ZIZ_STICKERS_PER_DAY", "2")); err != nil || c.StickersPerDay < 1 {
		return nil, errors.New("ZIZ_STICKERS_PER_DAY must be a positive integer")
	}
	c.ImageProvider = strings.ToLower(strings.TrimSpace(get("ZIZ_IMAGE_PROVIDER", "openai")))
	if c.Stickers {
		switch c.ImageProvider {
		case "openai":
		default:
			return nil, fmt.Errorf("ZIZ_IMAGE_PROVIDER=%q: пока реализован только openai", c.ImageProvider)
		}
		if c.ImageProvider == "openai" && c.OpenAIKey == "" {
			return nil, errors.New("ZIZ_STICKERS включён с ZIZ_IMAGE_PROVIDER=openai, но нет OPENAI_API_KEY")
		}
	}
	c.ImageModel = strings.TrimSpace(get("ZIZ_IMAGE_MODEL", "gpt-image-1-mini"))
	switch strings.ToLower(get("ZIZ_PHOTO_EDIT", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.PhotoEdit = true
	default:
		return nil, errors.New("ZIZ_PHOTO_EDIT must be on or off")
	}
	if c.PhotoEditPerDay, err = strconv.Atoi(get("ZIZ_PHOTO_EDIT_PER_DAY", "10")); err != nil || c.PhotoEditPerDay < 1 {
		return nil, errors.New("ZIZ_PHOTO_EDIT_PER_DAY must be a positive integer")
	}
	if c.PhotoEdit && c.ImageProvider == "openai" && c.OpenAIKey == "" {
		return nil, errors.New("ZIZ_PHOTO_EDIT включён с ZIZ_IMAGE_PROVIDER=openai, но нет OPENAI_API_KEY")
	}
	switch strings.ToLower(get("ZIZ_FLIGHTS", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Flights = true
	default:
		return nil, errors.New("ZIZ_FLIGHTS must be on or off")
	}
	if c.FlightsToken, err = resolveSecret(os.Getenv("ZIZ_FLIGHTS_TOKEN")); err != nil {
		return nil, fmt.Errorf("ZIZ_FLIGHTS_TOKEN: %w", err)
	}
	c.FlightsMarker = strings.TrimSpace(get("ZIZ_FLIGHTS_MARKER", ""))
	if c.ProactiveMaxDay, err = strconv.Atoi(get("ZIZ_PROACTIVE_MAX_DAY", "3")); err != nil {
		return nil, fmt.Errorf("ZIZ_PROACTIVE_MAX_DAY: %w", err)
	}
	if c.RecipesMax, err = strconv.Atoi(get("ZIZ_RECIPES_MAX", "10")); err != nil || c.RecipesMax < 1 {
		return nil, errors.New("ZIZ_RECIPES_MAX: укажи целое число не меньше 1")
	}
	if c.GitHubOAuthClientID, err = resolveSecret(os.Getenv("ZIZ_GITHUB_OAUTH_CLIENT_ID")); err != nil {
		return nil, fmt.Errorf("ZIZ_GITHUB_OAUTH_CLIENT_ID: %w", err)
	}
	if c.GitHubOAuthClientSecret, err = resolveSecret(os.Getenv("ZIZ_GITHUB_OAUTH_CLIENT_SECRET")); err != nil {
		return nil, fmt.Errorf("ZIZ_GITHUB_OAUTH_CLIENT_SECRET: %w", err)
	}
	switch strings.ToLower(get("ZIZ_MOBILE", "off")) {
	case "", "off", "false", "0":
	case "on", "true", "1":
		c.Mobile = true
	default:
		return nil, errors.New("ZIZ_MOBILE must be on or off")
	}
	c.MobileOrigins = nil
	for origin := range strings.SplitSeq(get("ZIZ_MOBILE_ORIGINS", ""), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			c.MobileOrigins = append(c.MobileOrigins, origin)
		}
	}
	if c.Mobile && len(c.SecretKey) == 0 {
		return nil, errors.New("ZIZ_MOBILE включён, но нет ZIZ_SECRET_KEY (нужен для хранения токенов приложения)")
	}
	if c.Mobile && c.PublicURL == "" {
		return nil, errors.New("ZIZ_MOBILE включён, но нет ZIZ_PUBLIC_URL (нужен HTTPS-адрес для приложения)")
	}

	return c, nil
}

func defaultLocalNoThink(model string) bool {
	name := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(name, "qwen3") && !strings.Contains(name, "instruct")
}

// Has reports whether a channel is enabled.
func (c *Config) Has(channel string) bool { return slices.Contains(c.Channels, channel) }

// resolveSecret returns the value as is, or reads it from the macOS Keychain
// when written as "keychain:<service>/<account>" — so keys never sit in .env
// in plain text. macOS asks once whether ziz may read the item.
func resolveSecret(v string) (string, error) {
	v = strings.TrimSpace(v)
	ref, ok := strings.CutPrefix(v, "keychain:")
	if !ok {
		return v, nil
	}
	service, account, ok := strings.Cut(ref, "/")
	if !ok || service == "" || account == "" {
		return "", fmt.Errorf("expected keychain:<service>/<account>, got %q", v)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second) // time to click "Allow"
	defer cancel()
	out, err := exec.CommandContext(ctx, "security", "find-generic-password", "-s", service, "-a", account, "-w").Output()
	if err != nil {
		return "", fmt.Errorf("read Keychain item %s/%s: %w", service, account, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Allowed reports whether any of the sender's identities is on the allow-list.
// For Telegram pass both "tg:<chat id>" and "@username".
func (c *Config) Allowed(identities ...string) bool {
	if len(c.AllowedHandles) == 0 {
		return true
	}
	for _, id := range identities {
		if id != "" && c.AllowedHandles[NormalizeHandle(id)] {
			return true
		}
	}
	return false
}

// NormalizeHandle canonicalises a sender id:
//
//	"+7 (771) 306-16-16", "87713061616" → "+77713061616"
//	"Ziz.Bot@iCloud.com"                 → "ziz.bot@icloud.com"
//	"@Rauan"                             → "@rauan"   (Telegram username)
//	"tg:123456"                          → "tg:123456" (Telegram chat id)
//	"wa:7701…@s.whatsapp.net"            → unchanged   (WhatsApp chat)
func NormalizeHandle(h string) string {
	h = strings.TrimSpace(h)
	if h == "" || strings.HasPrefix(h, "tg:") || strings.HasPrefix(h, "wa:") || strings.HasPrefix(h, "tgg:") || strings.HasPrefix(h, "wag:") || strings.HasPrefix(h, "img:") {
		return h
	}
	if strings.Contains(h, "@") {
		return strings.ToLower(h)
	}
	var b strings.Builder
	for _, r := range h {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if d == "" {
		return ""
	}
	if len(d) == 11 && d[0] == '8' { // local Kazakh format
		d = "7" + d[1:]
	}
	return "+" + d
}

func get(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(strings.TrimPrefix(k, "export "))
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}
