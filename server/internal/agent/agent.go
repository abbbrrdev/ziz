// Package agent is Ziz's brain: it turns an incoming message into replies,
// calling tools (kino.kz, memory, reminders) in a loop until Claude is done.
package agent

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/gov"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/gtasks"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/people"
	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/ticket"
	"github.com/rauan/ziz/internal/ticketon"
	"github.com/rauan/ziz/internal/weather"
)

const (
	maxSteps       = 8    // tool-use rounds per incoming message
	maxTokens      = 1024 // per model call
	historyForLLM  = 24   // past messages sent to the model
	maxToolPayload = 12_000
)

type LLM interface {
	Create(ctx context.Context, req claude.Request) (*claude.Response, error)
}

// MCPServer is an MCP server connected and listed at startup (see
// internal/mcp.Connect). A server that failed to connect simply shouldn't be
// in the slice passed to New — Ziz runs fine without it.
type MCPServer struct {
	Name   string
	Client *mcp.Client
	Tools  []mcp.Tool
}

type Agent struct {
	memoryIndexWG sync.WaitGroup
	llm           LLM
	kino          *kino.Client
	ticketon      *ticketon.Client
	weather       *weather.Client
	rates         *rates.Client
	store         *store.Store
	loc           *time.Location
	defaultCity   int
	log           *slog.Logger
	now           func() time.Time
	toolIndex     map[string]tool
	toolDefs      []claude.Tool

	liveCalls  *liveCallAgent    // nil unless the filtered-call feature is enabled
	places     places.Finder     // nil: no place search
	outreach   *outreach.Service // nil: Ziz can't write to businesses (e.g. in `ziz chat`)
	caller     Caller            // nil: Ziz can't phone businesses
	computer   Computers         // nil: no Ziz Desktop
	browser    BrowserTasks      // nil: cloud browser disabled
	codeAgents CodeAgents        // nil: ИИ-программисты выключены (ZIZ_CODE_AGENTS), задача 28
	shortLinks ShortLinker       // nil: find_places falls back to no map link at all (never raw coordinates)

	google     *google.Service // nil: mail not configured (ZIZ_GOOGLE_CLIENT_ID etc.)
	mail       *mail.Client
	mailMode   string // cfg.Outreach (off|test|live): test mode redirects replies to strangers
	mailTestTo string // ZIZ_MAIL_TEST_TO: where those replies go while mailMode == test
	// mailDraftMu/mailDraftPreviews cache email_draft_reply's recipient/
	// subject/body by Gmail draft id — see mail_draft_cache.go — so
	// email_send_draft's confirmation card (docs/security-audit-2026-11.md
	// #9) can show them without a bare, meaningless draft_id.
	mailDraftMu       sync.Mutex
	mailDraftPreviews map[string]mailDraftPreview

	calendar *calendar.Service // nil: no calendar at all (built-in needs ZIZ_DATA_DIR, which always exists — nil only in tests that don't set it)

	tasks                 *task.Store  // nil: long-running tasks disabled (tests that don't set it)
	taskLocks             *task.Locker // serializes Advance calls per task id
	recipes               *recipe.Store
	recipeGallery         bool
	recipeGalleryTools    bool
	recipePublished       func(context.Context, recipe.Recipe)
	recipeReviewer        func(context.Context, string) (bool, error)
	tickets               *ticket.Store
	connectors            *connector.Store
	connectorStart        func(string) (string, error)
	connectorOAuthStart   func(context.Context, string, string, string) (string, error)
	connectorGitHubStart  func(context.Context, string) (string, error)
	connectorRefresh      func(context.Context, connector.Connector, bool) (connector.Connector, error)
	connectorDisconnect   func(context.Context, string, string) error
	connectorOpen         connectorOpener
	connectorPendingMu    sync.Mutex
	connectorPending      map[string]pendingConnectorAction
	connectorCacheMu      sync.Mutex
	connectorCache        map[string]cachedConnectorSession
	codeTaskPendingMu     sync.Mutex
	codeTaskPending       map[string]pendingCodeTask
	groups                GroupActions
	groupHistory          *grouphistory.Store
	memory                *memory.Store
	memoryToolsRegistered bool
	rich                  RichActions
	orderLinker           OrderLinker          // nil: web_task orders aren't remembered for a direct-contact fallback
	orderFlow             OrderFlow            // nil: no direct ordering through a venue's WhatsApp (order_flow.go)
	branchAddr            branchAddressSources // order_branch_address.go: chain site, 2GIS last resort
	confirmGate           ConfirmGate          // nil: pending-gated tools (see confirm.go) report confirmation isn't set up
	briefingSender        BriefingSender
	holdCaller            HoldCaller // nil: «повиси на линии» unavailable (no telephony)
	rfqs                  RFQActions // nil: parallel requests for proposals disabled
	people                *people.Store
	gov                   *gov.Store
	govToolsRegistered    bool
	sites                 SitesActions
	boardgames            BoardgameActions
	meetup                MeetupActions
	communities           CommunityActions
	watches               WatchActions
	watchToolsRegistered  bool
	flights               FlightActions
	flightToolRegistered  bool

	// Elder mode (задача 19): nil elders means it is fully off.
	elders               *elder.Store
	notifyHelpers        HelperNotifier
	elderConsentCaller   func(context.Context, elder.Elder) error
	elderToolsRegistered bool

	// Mini-helpers (задача 24): nil helperActions means it is fully off.
	helperActions         HelperActions
	helperToolsRegistered bool

	// Google Tasks and Classroom (задача 26): both ride a.google above, just
	// with their own incremental scopes — nil clients mean the corresponding
	// flag (ZIZ_GTASKS/ZIZ_CLASSROOM) is off.
	gtasks                   *gtasks.Client
	gtasksToolsRegistered    bool
	classroom                *classroom.Client
	classroomToolsRegistered bool

	// Documents (задача 30): nil docs means ZIZ_DOCS is off.
	docs DocsActions

	// ResearchActions (задача 34): nil research means ZIZ_RESEARCH is off.
	research ResearchActions
	myData   MyDataActions

	// Stickers (задача 37): nil stickers means ZIZ_STICKERS is off.
	stickers StickerActions

	// Platonus: nil platonus means ZIZ_PLATONUS is off.
	platonus                PlatonusAccount
	platonusToolsRegistered bool

	// kino.kz seat booking: nil kinoBooking means ZIZ_KINO_BOOKING is off.
	kinoBooking                KinoBooking
	kinoBookingToolsRegistered bool

	// Ticketon.kz seat booking: nil ticketonBooking means ZIZ_TICKETON_BOOKING
	// is off. Catalog browsing (ticketon_movies/ticketon_sessions) needs no
	// login and is always registered, same as kino_movies/kino_sessions were.
	ticketonBooking                TicketonBooking
	ticketonBookingToolsRegistered bool

	// hasWebSearch gates the web_search prompt module (persona.go) — true
	// when an MCP server named "search" connected (see New below).
	hasWebSearch bool

	// skillGate is the mobile app's personal per-skill toggle (see
	// SkillGate, SetSkillGate) — nil until *app wires it (ZIZ_MOBILE=on).
	skillGate SkillGate
}

// Caller places a phone call in the background; the result comes back to
// the person's conversation later. It returns the number actually dialled.
type Caller func(ctx context.Context, owner string, req CallRequest) (target string, err error)

type CallRequest struct {
	Business, Phone, Purpose, Allowed, OnBehalf string
	TaskID                                      string // links the call to a long-running task (internal/task), if any
}

// Computers runs tasks on computers with Ziz Desktop that this person may
// operate (their own, or a relative's / colleague's they help).
type Computers interface {
	List(handle string) []ComputerInfo
	Start(ctx context.Context, handle, computer, instruction, taskID string) error
	Stop(handle, computer string) bool
}

type BrowserTasks interface {
	Start(ctx context.Context, owner, taskID, instruction string, confirmed bool) (string, error)
	StartAt(ctx context.Context, owner, taskID, instruction, site string, confirmed bool) (string, error)
	Stop(owner string) bool
	Confirm(owner, taskID string) bool
}

func (a *Agent) SetBrowser(b BrowserTasks) { a.browser = b }

// PlatonusAccount is app-owned because connecting needs a real browser
// session (internal/browser) to test the login — internal/agent never
// touches that package directly, same reasoning as BrowserTasks above.
type PlatonusAccount interface {
	// Connect validates url+email+password with an immediate login attempt
	// and stores them only on success. Returns a short status line for chat.
	Connect(ctx context.Context, owner, url, email, password string) (string, error)
	// Status reports the last cached check without logging in again; ok is
	// false if owner never connected.
	Status(owner string) (summary string, ok bool)
	// Disconnect removes owner's saved credential; ok is false if there was none.
	Disconnect(owner string) (ok bool, err error)
}

// MyDataActions is app-owned because export delivery and deletion touch many
// stores and must not expose their credentials to the model. RequestDelete
// sends the detailed plan as its own message and returns a short summary
// for the confirmation card (internal/agent/confirm.go); Delete performs
// the real erasure — by the time it's called, Agent.RunConfirmedTool has
// already verified a person's "Да" on that exact card (see
// docs/security-audit-2026-11.md #9), so Delete itself needs no
// confirmation token.
type MyDataActions interface {
	Summary(context.Context, string) (string, error)
	Export(context.Context, string) error
	RequestDelete(context.Context, string) (string, error)
	Delete(context.Context, string) (string, error)
	DeleteDocuments(context.Context, string) (int, error)
	DeleteSites(context.Context, string) (int, error)
}

func (a *Agent) SetMyData(m MyDataActions) {
	a.myData = m
	for _, t := range myDataTools() {
		if _, exists := a.toolIndex[t.def.Name]; !exists {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

type ComputerInfo struct {
	Name         string
	Online, Busy bool
	OS           string // mac | windows | "" (never connected)
}

// SetComputer lets Ziz operate the person's Mac.
func (a *Agent) SetComputer(c Computers) { a.computer = c }

// CodeAgents hands coding tasks to external AI coding agents (Codex, Claude
// Code, Cursor) — задача 28. Implemented in internal/app on top of
// internal/codeagent; kept as a small local interface so this package
// doesn't need to import either GitHub or internal/desktop directly.
type CodeAgents interface {
	// Status lists what's usable for handle: whether GitHub is connected,
	// and which computers (with Ziz Desktop) have a folder whitelist.
	Status(ctx context.Context, handle string) (CodeAgentsStatus, error)
	Start(ctx context.Context, handle string, req CodeTaskRequest) (CodeTaskInfo, error)
	Task(ctx context.Context, handle, id string) (CodeTaskInfo, error)
	Cancel(ctx context.Context, handle, id string) error
	// Push pushes an already-reviewed desktop-mode diff and opens the PR.
	Push(ctx context.Context, handle, id string) (CodeTaskInfo, error)
	AllowFolder(handle, device, dir string) (label string, err error)
	// DeviceAgentWarned/MarkDeviceAgentWarned gate the one-time «this agent
	// gets access to this folder» warning per (handle, device, agent).
	DeviceAgentWarned(handle, device, agent string) bool
	MarkDeviceAgentWarned(handle, device, agent string) error
	// RepoPublic reports whether a GitHub-mode repo is publicly visible, so
	// code_task can warn before the task text goes into a public issue.
	RepoPublic(ctx context.Context, handle, repo string) (bool, error)
}

type CodeAgentsStatus struct {
	GitHub  bool
	Devices []CodeDevice
}

type CodeDevice struct {
	Name  string
	Repos []string
}

// CodeTaskRequest is one ask for code_task: either Repo (GitHub mode) or
// both Device and Dir (desktop mode) must be set, never both ways at once.
type CodeTaskRequest struct {
	Agent  string
	Task   string
	Repo   string
	Device string
	Dir    string
}

type CodeTaskInfo struct {
	ID, Mode, Agent, State string
	PRURL, Branch, Diff    string
	Summary, Error         string
}

// SetCodeAgents enables code_agents/code_task and friends, only when
// ZIZ_CODE_AGENTS=on.
func (a *Agent) SetCodeAgents(c CodeAgents) { a.codeAgents = c }

// SetCaller lets Ziz phone businesses (voice calls).
func (a *Agent) SetCaller(c Caller) { a.caller = c }

// SetTicketonClient replaces the default ticketon.kz client New() wires in —
// New always registers ticketon_movies/ticketon_sessions unconditionally
// (see ticketonCatalogTools), so a harness that must never reach the real
// internet (tools/prompt-eval, задача "Промпты, часть 2" п.2) needs a way
// to point them at a local fixture server instead.
func (a *Agent) SetTicketonClient(c *ticketon.Client) { a.ticketon = c }

// SetPlaces enables find_places (2GIS or OpenStreetMap).
func (a *Agent) SetPlaces(f places.Finder) { a.places = f }

// ShortLinker turns a server-built https map URL (2GIS, Google Maps,
// OpenStreetMap) into a short /l/<id> link — implemented by *app via
// internal/shortlink. find_places uses it instead of ever printing a
// place's raw latitude/longitude when it has no street address.
type ShortLinker interface {
	Shorten(longURL string) (string, error)
}

// SetShortLinker lets find_places turn a place's coordinates into a short
// "📍 На карте" link instead of printing them.
func (a *Agent) SetShortLinker(s ShortLinker) { a.shortLinks = s }

// SetOutreach lets Ziz write to businesses in WhatsApp on the person's behalf.
func (a *Agent) SetOutreach(s *outreach.Service) { a.outreach = s }

// SetMail enables the email tools (internal/google + internal/mail). mode
// and testTo mirror ZIZ_OUTREACH/ZIZ_MAIL_TEST_TO: in test mode, mail to
// anyone other than the connected account itself is redirected to testTo.
func (a *Agent) SetMail(g *google.Service, m *mail.Client, mode, testTo string) {
	a.google, a.mail, a.mailMode, a.mailTestTo = g, m, mode, testTo
}

// SetCalendar enables the calendar tools and the booking hooks (outreach,
// voice) that put confirmed reservations straight into it.
func (a *Agent) SetCalendar(c *calendar.Service) { a.calendar = c }

// SetTasks enables the long-running task engine (task_create and friends,
// Advance).
func (a *Agent) SetTasks(t *task.Store) { a.tasks, a.taskLocks = t, task.NewLocker() }

// SetRecipes enables reusable scheduled automations.
func (a *Agent) SetRecipes(r *recipe.Store) { a.recipes = r }

// SetRecipeGallery enables the public recipe catalog tools. The recipes
// themselves keep working while the catalog is off.
func (a *Agent) SetRecipeGallery(enabled bool) {
	a.recipeGallery = enabled
	if !enabled || a.recipeGalleryTools {
		return
	}
	for _, t := range galleryRecipeTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.recipeGalleryTools = true
}

// SetRecipePublishedNotifier delivers a verified pending recipe to the
// trusted moderation channel. It is wired by app only after channels exist.
func (a *Agent) SetRecipePublishedNotifier(fn func(context.Context, recipe.Recipe)) {
	a.recipePublished = fn
}

// SetRecipeReviewer replaces the model-based safety check in tests.
func (a *Agent) SetRecipeReviewer(fn func(context.Context, string) (bool, error)) {
	a.recipeReviewer = fn
}

// SetTickets enables the opt-in handoff queue for human operators.
func (a *Agent) SetTickets(t *ticket.Store) { a.tickets = t }
func (a *Agent) SetConnectors(s *connector.Store, start func(string) (string, error)) {
	a.connectors, a.connectorStart = s, start
}
func (a *Agent) SetConnectorOAuthStart(f func(context.Context, string, string, string) (string, error)) {
	a.connectorOAuthStart = f
}
func (a *Agent) SetConnectorGitHubStart(f func(context.Context, string) (string, error)) {
	a.connectorGitHubStart = f
}
func (a *Agent) SetConnectorRefresh(f func(context.Context, connector.Connector, bool) (connector.Connector, error)) {
	a.connectorRefresh = f
}
func (a *Agent) SetConnectorDisconnect(f func(context.Context, string, string) error) {
	a.connectorDisconnect = f
}

// GroupActions is supplied by app. It keeps messenger-specific polls and
// direct messages outside the agent while allowing the group tools to remain
// identical for Telegram, WhatsApp and iMessage.
type GroupActions interface {
	CreatePoll(context.Context, group.Message, string, []string, bool) (group.Poll, error)
	ClosePoll(context.Context, group.Message, string) (group.Result, error)
	LinkBrowser(group.Message, string)
	DirectMessage(context.Context, group.Message, group.Author, string) error
}

func (a *Agent) SetGroupActions(actions GroupActions) { a.groups = actions }

// SetGroupHistory enables the opt-in, encrypted catch-up tool.
func (a *Agent) SetGroupHistory(history *grouphistory.Store) { a.groupHistory = history }

// SetMemory enables the separate encrypted personal RAG index. It only affects
// Handle; HandleGroup and Business drafts deliberately never enter this path.
func (a *Agent) SetMemory(m *memory.Store) {
	a.memory = m
	if m == nil || a.memoryToolsRegistered {
		return
	}
	for _, t := range memoryTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.memoryToolsRegistered = true
}

func New(llm LLM, k *kino.Client, w *weather.Client, rt *rates.Client, st *store.Store, loc *time.Location, defaultCity int, log *slog.Logger, mcpServers []MCPServer) *Agent {
	a := &Agent{llm: llm, kino: k, ticketon: ticketon.New(), weather: w, rates: rt, store: st, loc: loc, defaultCity: defaultCity, log: log, now: time.Now, connectorPending: map[string]pendingConnectorAction{}, connectorCache: map[string]cachedConnectorSession{}, codeTaskPending: map[string]pendingCodeTask{}}
	for _, s := range mcpServers {
		if strings.EqualFold(s.Name, "search") {
			a.hasWebSearch = true
			break
		}
	}
	a.toolIndex = map[string]tool{}
	for _, t := range slices.Concat(a.tools(), ticketonCatalogTools(), businessTools(), mailTools(), calendarTools(), taskTools(), recipeTools(), ticketTools(), connectorTools(), callTools(), holdTools(), browserTools(), groupTools(), groupCatchupTools(), richTools(), rfqTools(), briefingTools(), peopleTools(), codeAgentsTools(), languageTools(), orderFlowTools()) {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	for _, t := range mcpTools(mcpServers) {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	return a
}

// HandleGroup processes a message addressed to Ziz in a group. The group
// handle, never the author's private handle, owns history, tasks and
// reminders. The author remains in toolCtx only to protect confirmations and
// payment/live-view handoffs.
