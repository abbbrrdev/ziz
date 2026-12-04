// Package config loads Ziz settings from the environment and an optional .env file.
package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Asia/Almaty works even on minimal servers without tzdata
)

const (
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"

	ChannelTelegram = "telegram"
	ChannelIMessage = "imessage"
	ChannelWhatsApp = "whatsapp" // plugin, built from the whatsapp/ module
)

type Config struct {
	Heroes bool // ZIZ_HEROES enables original AI characters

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
	HealthAddr     string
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
	TwoGISKey     string        // ZIZ_2GIS_KEY: 2GIS key (demo); a last resort after OSM — never logged
	TwoGISLimit   int           // ZIZ_2GIS_MONTHLY_LIMIT: 2GIS requests per month (default 1000)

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
	LiveCalls   bool   // ZIZ_LIVE_CALLS=on: live calls, off by default
	CallsDirect bool   // ZIZ_CALLS_DIRECT=on: legacy direct audio, off by default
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
	CallMax time.Duration // ZIZ_CALL_MAX, default 3m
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
	TrustedProxies string // ZIZ_TRUSTED_PROXIES: comma-separated IP/CIDRs; empty trusts no proxy
	PublicAddr     string // ZIZ_PUBLIC_ADDR, default 127.0.0.1:8790
	TunnelAddr     string // ZIZ_TUNNEL_ADDR, loopback listener for Cloudflare
	PublicURL      string // ZIZ_PUBLIC_URL, e.g. https://ziz.example.kz; empty = no public features

	SecretKey []byte // ZIZ_SECRET_KEY, 32 bytes base64: encrypts OAuth tokens and the like at rest
	// PreEncryptRetentionDays is how long data/.encrypted-backup-<date>/ backup
	// copies (made while migrating a legacy plaintext store to encrypted,
	// задача 54) are kept before cleanup removes them; 0 disables cleanup
	// entirely, keeping every backup indefinitely.
	PreEncryptRetentionDays int // ZIZ_PRE_ENCRYPT_RETENTION_DAYS, default 0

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
	// Push sends an Expo push notification alongside every Ziz-initiated
	// message to someone with the mobile app installed (reminders, briefing,
	// venue replies, call summaries, price watches, deadlines, cross-device
	// forwards) — see internal/mobileapi/push.go. PushPerHour caps how many
	// pushes one person can receive per hour.
	Push        bool // ZIZ_PUSH=on, requires Mobile
	PushPerHour int  // ZIZ_PUSH_PER_HOUR, default 20
	// Telegram Business messages stay isolated from personal memory.
	BusinessMode        bool   // ZIZ_BUSINESS_MODE=on
	AltegioPartnerToken string // ZIZ_ALTEGIO_PARTNER_TOKEN
	TGBusiness          bool   // ZIZ_TG_BUSINESS=on
	TGBusinessTTLDays   int    // ZIZ_TG_BUSINESS_TTL_DAYS, default 7
	TGBusinessTestTo    string // ZIZ_TG_BUSINESS_TEST_TO=tg:<chat_id>, optional test-only recipient
	// Photos enables one cloud vision classification for incoming images. It
	// remains opt-in because a photo is sent to the configured model provider.
	Photos       bool   // ZIZ_PHOTOS=on
	PhotoShop    bool   // ZIZ_PHOTO_SHOP=on: identify a purchasable item and search KZ stores
	PhotoActions bool   // ZIZ_PHOTO_ACTIONS=on: offer actions based on a photo
	PhotoModel   string // ZIZ_PHOTO_MODEL, default ZIZ_MODEL
	// Statements enables local parsing of PDF bank statements. The source PDF
	// is never stored; a subscription summary is saved only after consent.
	Statements bool // ZIZ_STATEMENTS=on
	// Birthdays enables private birthday memory, gift ideas and flower-order
	// preparation. It stays opt-in because it stores relationship details.
	Birthdays bool // ZIZ_BIRTHDAYS=on
	// Gov enables private document-expiry reminders and official government
	// service guides. It stores no IIN, identity-document number or login data.
	Gov bool // ZIZ_GOV=on
	// Platonus enables connecting a university Platonus account: Ziz stores
	// the password encrypted and logs in itself to check grades/schedule.
	// Deliberately opt-in — unlike Gov, this does store a real password.
	Platonus bool // ZIZ_PLATONUS=on
	// KinoBooking lets Ziz pick a seat on kino.kz and create a real order
	// (not payment) under the person's own account. kino.kz has no password
	// at all, only a one-time code, so nothing is stored — the person logs
	// in live through the same browser live-view web_task uses, which this
	// also needs configured (OPENAI_API_KEY, ZIZ_PUBLIC_URL, ZIZ_SECRET_KEY).
	KinoBooking bool // ZIZ_KINO_BOOKING=on
	// TicketonBooking is ticket.kz's replacement for KinoBooking: login is
	// phone + one-time code (typed by the automation itself, not a live
	// view — see docs/architecture/ticketon.md) and the payment page is a
	// standalone public site needing no ticketon.kz session at all, so no
	// browser live-view plumbing is needed for this one either.
	TicketonBooking bool // ZIZ_TICKETON_BOOKING=on
	// Sites enables private mini-sites (invitations, business cards and menus)
	// and their public RSVP endpoint.
	Sites                 bool            // ZIZ_SITES=on
	SitesPerUser          int             // ZIZ_SITES_PER_USER, active sites per owner
	SitesUnlimitedHandles map[string]bool // ZIZ_SITES_UNLIMITED_HANDLES, comma-separated: no active-site cap for these owners
	// Boardgames enables задача 50 ("собрать друзей на настолки"): a group
	// poll and/or (needs ZIZ_SITES=on) a short link page to gather evening
	// availability, plus a venue search/RFQ follow-up (ZIZ_RFQ).
	Boardgames, Meetup bool // ZIZ_BOARDGAMES=on, ZIZ_MEETUP=on
	// Communities enables задача 53 ("сообщества по интересам"): registering
	// an existing Telegram group as a public/private catalog entry by topic
	// and city, with a complaint-driven hide-from-catalog threshold.
	// CommunityTopics is the fixed allow-list a community's topic must match.
	Communities              bool     // ZIZ_COMMUNITIES=on
	CommunityTopics          []string // ZIZ_COMMUNITY_TOPICS, comma-separated
	CommunityReportThreshold int      // ZIZ_COMMUNITY_REPORT_THRESHOLD, distinct complaints that hide a community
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
		ChatDB:     get("ZIZ_CHAT_DB", filepath.Join(home, "Library", "Messages", "chat.db")),
		DataDir:    get("ZIZ_DATA_DIR", "data"),
		HTTPAddr:   get("ZIZ_HTTP_ADDR", "127.0.0.1:8787"),
		HealthAddr: get("ZIZ_HEALTH_ADDR", "127.0.0.1:8792"),
		HTTPToken:  httpToken,
		Reasoning:  get("ZIZ_REASONING", "low"),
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

	if err := loadChannelsAndRouter(c); err != nil {
		return nil, err
	}

	if err := loadFeatureToggles(c); err != nil {
		return nil, err
	}

	if err := loadCalls(c); err != nil {
		return nil, err
	}
	if err := loadDesktopAndBrowser(c); err != nil {
		return nil, err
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

	if err := loadAccessAndOperators(c); err != nil {
		return nil, err
	}
	if err := loadGroupsAndMessaging(c); err != nil {
		return nil, err
	}
	if err := loadMemoryAndMCP(c); err != nil {
		return nil, err
	}

	if err := loadPublicURLAndSecret(c); err != nil {
		return nil, err
	}

	if err := loadGoogleAndDocs(c); err != nil {
		return nil, err
	}
	if err := loadMediaAndMobile(c); err != nil {
		return nil, err
	}
	if err := validateListeners(c); err != nil {
		return nil, err
	}
	return c, nil
}
