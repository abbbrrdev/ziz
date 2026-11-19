// Package agent is Ziz's brain: it turns an incoming message into replies,
// calling tools (kino.kz, memory, reminders) in a loop until Claude is done.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/weather"
	"github.com/rauan/ziz/internal/widget"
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
	llm         LLM
	kino        *kino.Client
	weather     *weather.Client
	rates       *rates.Client
	store       *store.Store
	loc         *time.Location
	defaultCity int
	log         *slog.Logger
	now         func() time.Time
	toolIndex   map[string]tool
	toolDefs    []claude.Tool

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
	briefingSender        BriefingSender
	holdCaller            HoldCaller // nil: «повиси на линии» unavailable (no telephony)
	rfqs                  RFQActions // nil: parallel requests for proposals disabled
	people                *people.Store
	gov                   *gov.Store
	govToolsRegistered    bool
	sites                 SitesActions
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

// MyDataActions is app-owned because export delivery and deletion touch many
// stores and must not expose their credentials to the model.
type MyDataActions interface {
	Summary(context.Context, string) (string, error)
	Export(context.Context, string) error
	RequestDelete(context.Context, string) (string, error)
	ConfirmDelete(string) bool
	Delete(context.Context, string, string) (string, error)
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
	a := &Agent{llm: llm, kino: k, weather: w, rates: rt, store: st, loc: loc, defaultCity: defaultCity, log: log, now: time.Now, connectorPending: map[string]pendingConnectorAction{}, connectorCache: map[string]cachedConnectorSession{}, codeTaskPending: map[string]pendingCodeTask{}}
	a.toolIndex = map[string]tool{}
	for _, t := range slices.Concat(a.tools(), businessTools(), mailTools(), calendarTools(), taskTools(), recipeTools(), ticketTools(), connectorTools(), callTools(), holdTools(), browserTools(), groupTools(), groupCatchupTools(), richTools(), rfqTools(), briefingTools(), peopleTools(), codeAgentsTools()) {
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
func (a *Agent) HandleGroup(ctx context.Context, message group.Message) ([]string, error) {
	if message.GroupID == "" || message.Author.ID == "" {
		return nil, errors.New("group and author are required")
	}
	message.Text = gov.RedactSensitive(message.Text)
	ctx = usage.With(ctx, message.GroupID, usage.FeatureChat)
	now := a.now().In(a.loc)
	ctx = claude.WithTurn(ctx)
	u := a.store.User(message.GroupID, 0)
	tc := toolCtx{handle: message.GroupID, author: message.Author, group: &message, city: a.defaultCity, now: now, userText: message.Text}
	known, cityKnown := kino.CityByID(u.City)
	if cityKnown {
		tc.city = known.ID
	}
	def, _ := kino.CityByID(a.defaultCity)
	msgs := historyMessages(u.History)
	msgs = append(msgs, claude.UserText(message.Author.Name+": "+message.Text))
	system := []claude.Block{{Type: "text", Text: groupSystemPrompt(message, now, known.Name, def.Name), CacheControl: &claude.CacheControl{Type: "ephemeral"}}}
	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return nil, err
	}
	reply = strings.TrimSpace(reply)
	if reply == "" {
		reply = "👍"
	}
	if err := a.store.AppendHistory(message.GroupID,
		store.Turn{Role: "user", Text: message.Author.Name + ": " + message.Text, At: now},
		store.Turn{Role: "assistant", Text: reply, At: a.now()},
	); err != nil {
		a.log.Warn("save group history", "err", err)
	}
	a.log.Info("group answered", "group", message.GroupID, "author", message.Author.ID)
	return SplitBubbles(reply), nil
}

// Handle processes one message from `handle` and returns the replies to send
// (Ziz may answer with several short bubbles).
func (a *Agent) Handle(ctx context.Context, handle, text string) ([]string, error) {
	ctx = usage.With(ctx, handle, usage.FeatureChat)
	text = gov.RedactSensitive(text)
	now := a.now().In(a.loc)
	ctx = claude.WithTurn(ctx) // routing state for all model calls of this message

	if cmd := strings.ToLower(strings.TrimSpace(text)); cmd == "/reset" || cmd == "/сброс" {
		if err := a.store.ResetHistory(handle); err != nil {
			return nil, err
		}
		return []string{"Окей, начали с чистого листа 🙂"}, nil
	}
	if a.memory != nil {
		if forgetAllCommand(text) {
			if err := a.memory.ForgetAll(handle); err != nil {
				return nil, err
			}
			if err := a.store.ForgetPersonal(handle); err != nil {
				return nil, err
			}
			return []string{"Готово — удалила твою долгую память, факты и историю. Начнём с чистого листа."}, nil
		}
		if forgetThisCommand(text) {
			fact, found, err := a.memory.ForgetLatest(handle)
			if err != nil {
				return nil, err
			}
			if !found {
				return []string{"Не нашла, что именно забыть. Напиши факт целиком — удалю сразу."}, nil
			}
			if _, err := a.store.Forget(handle, fact.Text); err != nil {
				return nil, err
			}
			return []string{"Готово, это больше не храню."}, nil
		}
	}

	if a.elders != nil {
		if e, ok := a.elders.FindByPhone(handle); ok && e.ConsentHelp {
			if reply, handled := a.elderGuard(ctx, e, text, now); handled {
				if err := a.store.AppendHistory(handle,
					store.Turn{Role: "user", Text: text, At: now},
					store.Turn{Role: "assistant", Text: reply, At: a.now()},
				); err != nil {
					a.log.Warn("elder: save history", "err", err)
				}
				return SplitBubbles(reply), nil
			}
			return a.handleElder(ctx, e, handle, text, now)
		}
	}

	u := a.store.User(handle, 0) // City 0 = not known yet
	tc := toolCtx{handle: handle, city: a.defaultCity, now: now, userText: text}
	known, cityKnown := kino.CityByID(u.City)
	if cityKnown {
		tc.city = known.ID
	}
	def, _ := kino.CityByID(a.defaultCity)

	msgs := historyMessages(u.History)
	msgs = append(msgs, claude.UserText(text))

	system := []claude.Block{{
		Type: "text", Text: systemPrompt(u, now, known.Name, def.Name, a.outreach.Active(handle)) + a.peopleLine(handle) + a.computerLine(handle) + a.tasksLine(handle),
		CacheControl: &claude.CacheControl{Type: "ephemeral"},
	}}
	if context := a.memoryContext(ctx, handle, text); context != "" {
		system = append(system, claude.Block{Type: "text", Text: context})
	}

	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return nil, err
	}
	reply = strings.TrimSpace(gov.RedactSensitive(reply))
	if reply == "" {
		reply = "👍"
	}
	if t := claude.TurnFrom(ctx); t != nil {
		model := "cloud"
		if !t.Cloud && t.Local > 0 {
			model = "local"
		}
		a.log.Info("answered", "handle", handle, "model", model, "steps", t.Steps, "local_steps", t.Local, "escalated", t.Reason)
	}
	if err := a.store.AppendHistory(handle,
		store.Turn{Role: "user", Text: text, At: now},
		store.Turn{Role: "assistant", Text: reply, At: a.now()},
	); err != nil {
		a.log.Warn("save history", "err", err)
	}
	if !isForgetRequest(text) {
		a.indexMemory(ctx, handle,
			memory.Record{Role: "user", Text: text, At: now},
			memory.Record{Role: "assistant", Text: reply, At: a.now()},
		)
	}
	return SplitBubbles(reply), nil
}

// runConversation runs the tool-use loop for one exchange and returns the
// model's final text reply, unprocessed (no 👍 fallback, not yet
// bubble-split or recorded to history — callers with different reply
// semantics, namely Handle and Advance, do that themselves). msgs must
// already end with the new message to answer.
func (a *Agent) runConversation(ctx context.Context, tc toolCtx, system []claude.Block, msgs []claude.Message) (string, error) {
	for step := 0; ; step++ {
		if step == maxSteps {
			return "Что-то я закопался 😅 Давай попробуем ещё раз чуть проще?", nil
		}
		defs := a.toolDefs
		switch {
		case tc.toolsOverride != nil:
			defs = tc.toolsOverride
		case tc.group != nil:
			defs = groupToolDefs(a.toolDefs)
		case tc.elder != nil:
			defs = elderToolDefs(a.toolDefs)
		}
		resp, err := a.llm.Create(ctx, claude.Request{MaxTokens: maxTokens, System: system, Messages: msgs, Tools: defs})
		if err != nil {
			return "", err
		}
		a.log.Debug("llm", "handle", tc.handle, "step", step, "stop", resp.StopReason,
			"in", resp.Usage.InputTokens, "out", resp.Usage.OutputTokens, "cached", resp.Usage.CacheRead)

		if resp.StopReason != "tool_use" {
			return resp.Text(), nil
		}

		msgs = append(msgs, claude.Message{Role: "assistant", Content: resp.Content})
		var results []claude.Block
		for _, b := range resp.Content {
			if b.Type == "tool_use" {
				results = append(results, a.runTool(ctx, tc, b))
			}
		}
		msgs = append(msgs, claude.Message{Role: "user", Content: results})
	}
}

// briefingSection is one card block ("🌤 Погода", "💱 Курсы", …); see Briefing.
type briefingSection struct {
	header string
	facts  []string
}

// briefingFacts gathers the morning briefing's facts grouped by card section
// (see docs/tasks/13-rich-messages.md step 3), skipping any section that has
// nothing to say. Shared by Briefing (which turns it into prose for text
// channels) and BriefingWidget (task 14, which needs the raw structure).
func (a *Agent) briefingFacts(ctx context.Context, handle string, now time.Time) []briefingSection {
	u := a.store.User(handle, a.defaultCity)
	city, ok := kino.CityByID(u.City)
	if !ok {
		city, _ = kino.CityByID(a.defaultCity)
	}

	var sections []briefingSection
	add := func(header string, facts ...string) {
		if facts = slices.DeleteFunc(facts, func(s string) bool { return s == "" }); len(facts) > 0 {
			sections = append(sections, briefingSection{header, facts})
		}
	}

	var weather []string
	if fc, err := a.weather.Forecast(ctx, city.Lat, city.Lon); err == nil {
		weather = append(weather, fmt.Sprintf("В %s сегодня от %.0f до %.0f°C, осадки %.1f мм, ветер до %.0f км/ч.",
			city.Name, fc.TempMinC, fc.TempMaxC, fc.PrecipMM, fc.WindMaxKMH))
	} else {
		a.log.Warn("briefing: weather", "handle", handle, "err", err)
	}
	if aq, err := a.weather.AirQuality(ctx, city.Lat, city.Lon); err == nil {
		weather = append(weather, fmt.Sprintf("Воздух: PM2.5 %.0f, европейский индекс качества воздуха (EAQI) %d.", aq.PM25, aq.EuropeanAQI))
	} else {
		a.log.Warn("briefing: air quality", "handle", handle, "err", err)
	}
	add("🌤 Погода", weather...)

	var rates []string
	if rs, err := a.rates.Rates(ctx); err == nil {
		for _, code := range []string{"USD", "EUR", "RUB"} {
			if r, ok := rs[code]; ok {
				rates = append(rates, fmt.Sprintf("%s: %.2f тенге (изменение за день %+.2f).", code, r.KZT, r.Change))
			}
		}
	} else {
		a.log.Warn("briefing: rates", "handle", handle, "err", err)
	}
	add("💱 Курсы", rates...)

	var today []string
	for _, r := range a.store.PendingReminders(handle) {
		if at := r.At.In(a.loc); at.Format(time.DateOnly) == now.Format(time.DateOnly) {
			today = append(today, at.Format("15:04")+" — "+r.Text)
		}
	}
	if a.calendar != nil {
		today = append(today, a.calendarBriefingFacts(ctx, handle, now)...)
	}
	add("📅 Сегодня", today...)

	var mailFacts []string
	if a.google != nil && a.mail != nil && a.google.Connected(handle) {
		mailFacts = a.mailBriefingFacts(ctx, handle)
	}
	add("✉️ Почта", mailFacts...)

	return sections
}

// BriefingWidget is briefingFacts shaped for the task-14 Telegram Widget
// (plain facts, no model call — the widget renders them directly, unlike
// Briefing's LLM-written prose for text channels).
func (a *Agent) BriefingWidget(ctx context.Context, handle string) (widget.BriefingData, error) {
	now := a.now().In(a.loc)
	sections := a.briefingFacts(ctx, handle, now)
	if len(sections) == 0 {
		return widget.BriefingData{}, errors.New("briefing: no data available (weather, rates and reminders all failed)")
	}
	data := widget.BriefingData{Date: now.Format("2006-01-02")}
	for _, s := range sections {
		data.Sections = append(data.Sections, widget.BriefingDataSection{Header: s.header, Lines: s.facts})
	}
	return data, nil
}

// Briefing composes the morning briefing for handle: weather, air quality,
// exchange rates and today's reminders, written by the model in Ziz's voice
// as a card with one labeled section per kind of fact that has data.
// The scheduler calls this once a day at the person's chosen time.
func (a *Agent) Briefing(ctx context.Context, handle string) (string, error) {
	ctx = usage.With(ctx, handle, usage.FeatureChat)
	now := a.now().In(a.loc)
	sections := a.briefingFacts(ctx, handle, now)
	if len(sections) == 0 {
		return "", errors.New("briefing: no data available (weather, rates and reminders all failed)")
	}

	var facts strings.Builder
	for _, s := range sections {
		fmt.Fprintf(&facts, "%s:\n%s\n\n", s.header, strings.Join(s.facts, "\n"))
	}
	prompt := "Собери утренний брифинг карточкой на " + now.Format("2006-01-02") + ": сначала жирным заголовок с сегодняшней датой " +
		"(словами, по-русски), потом для каждого раздела ниже, у которого есть факты, — жирным его заголовок ровно как написан " +
		"(эмодзи и всё), и под ним 1–2 коротких строки своими словами по его фактам. Разделы без фактов не упоминай и не выдумывай. " +
		"Факты:\n" + facts.String()
	resp, err := a.llm.Create(ctx, claude.Request{
		MaxTokens: 300,
		System:    []claude.Block{{Type: "text", Text: persona}},
		Messages:  []claude.Message{claude.UserText(prompt)},
	})
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(resp.Text())
	if text == "" {
		return "", errors.New("briefing: empty reply from the model")
	}
	return text, nil
}

// mailBriefingFacts looks at up to 3 important overnight emails for the
// morning briefing, using the same free rules + one short model call per
// candidate as the background poller (internal/mail.Candidate, JudgeEmail).
// Any failure (no token, Gmail error) is logged and simply yields no facts —
// the rest of the briefing still goes out.
func (a *Agent) mailBriefingFacts(ctx context.Context, handle string) []string {
	token, err := a.google.Token(ctx, handle)
	if err != nil {
		a.log.Warn("briefing: mail token", "handle", handle, "err", err)
		return nil
	}
	msgs, err := a.mail.Search(ctx, token, "newer_than:1d -category:promotions -category:social -category:forums", 8)
	if err != nil {
		a.log.Warn("briefing: mail search", "handle", handle, "err", err)
		return nil
	}
	var facts []string
	for _, m := range msgs {
		if len(facts) >= 3 {
			break
		}
		if !mail.Candidate(m) {
			continue
		}
		important, reason, err := a.JudgeEmail(ctx, m.From, m.Subject, m.Snippet)
		if err != nil || !important {
			continue
		}
		facts = append(facts, fmt.Sprintf("Письмо от %s: «%s» — %s.", m.From, m.Subject, reason))
	}
	return facts
}

// ScheduleEvent creates a calendar event for handle (their Google Calendar
// if connected and granted, otherwise Ziz's built-in one) and, when address
// is given, a "time to leave" reminder calendar.LeaveLead before it starts —
// the same reminder mechanism as set_reminder, so it needs no scheduler of
// its own. Used by calendar_add_event and the outreach/voice booking hooks.
func (a *Agent) ScheduleEvent(ctx context.Context, handle, title, address string, start, end time.Time, notes string) (calendar.Event, error) {
	if a.calendar == nil {
		return calendar.Event{}, errNoCalendar
	}
	provider, _ := a.calendar.Provider(handle)
	e, err := provider.Create(ctx, calendar.Event{Title: title, Location: address, Start: start, End: end, Notes: notes})
	if err != nil {
		return calendar.Event{}, err
	}
	if address != "" {
		leaveAt := start.Add(-calendar.LeaveLead)
		if leaveAt.After(a.now()) {
			text := fmt.Sprintf("Пора выезжать — %s в %s, адрес %s", title, start.In(a.loc).Format("15:04"), address)
			if _, err := a.store.AddReminder(handle, leaveAt, text); err != nil {
				a.log.Warn("calendar: leave reminder", "handle", handle, "err", err)
			}
		}
	}
	return e, nil
}

// calendarBriefingFacts lists today's events (Google Calendar or the
// built-in one, whichever handle actually uses) for the morning briefing.
func (a *Agent) calendarBriefingFacts(ctx context.Context, handle string, now time.Time) []string {
	provider, _ := a.calendar.Provider(handle)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	events, err := provider.List(ctx, dayStart, dayStart.AddDate(0, 0, 1))
	if err != nil {
		a.log.Warn("briefing: calendar", "handle", handle, "err", err)
		return nil
	}
	if len(events) == 0 {
		return nil
	}
	lines := make([]string, len(events))
	for i, e := range events {
		lines[i] = e.Start.In(a.loc).Format("15:04") + " — " + e.Title
	}
	return []string{"События на сегодня:\n" + strings.Join(lines, "\n")}
}

// JudgeEmail makes one short, cheap model call deciding whether a message
// that already passed the free rules (internal/mail.Candidate) deserves a
// proactive notice: from a real person, bank, government body, with a
// deadline or money involved — not a newsletter or notification. Used by
// both the background poller and mailBriefingFacts.
func (a *Agent) JudgeEmail(ctx context.Context, from, subject, snippet string) (important bool, reason string, err error) {
	prompt := fmt.Sprintf("Письмо от %q, тема %q, начало текста: %q.\n"+
		"Это важное письмо, которое стоит показать человеку сразу (от конкретного человека, банка, госоргана, "+
		"с дедлайном или деньгами), а не рассылка/уведомление/реклама?\n"+
		`Ответь строго JSON без markdown и пояснений: {"important": true/false, "reason": "одна короткая причина по-русски"}`,
		from, subject, snippet)
	resp, err := a.llm.Create(ctx, claude.Request{MaxTokens: 150, Messages: []claude.Message{claude.UserText(prompt)}})
	if err != nil {
		return false, "", err
	}
	text := strings.TrimSpace(resp.Text())
	text = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```"), "```")
	var out struct {
		Important bool   `json:"important"`
		Reason    string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &out); err != nil {
		return false, "", fmt.Errorf("judge email: bad model response %q: %w", text, err)
	}
	return out.Important, out.Reason, nil
}

func (a *Agent) runTool(ctx context.Context, tc toolCtx, call claude.Block) claude.Block {
	res := claude.Block{Type: "tool_result", ToolUseID: call.ID}
	if tc.group != nil && !groupToolAllowed(call.Name) {
		res.Content, res.IsError = "этот инструмент личный и недоступен в группе; попроси автора написать Ziz в личку", true
		return res
	}
	if tc.automation && externalAutomationTool(call.Name) {
		res.Content, res.IsError = "автоматизация не может выполнять внешнее действие без нового явного подтверждения человека; предложи его в ответе", true
		return res
	}
	t, ok := a.toolIndex[call.Name]
	if !ok {
		res.Content, res.IsError = "unknown tool "+call.Name, true
		return res
	}
	if names := toolLogFrom(ctx); names != nil {
		*names = append(*names, call.Name)
	}
	start := time.Now()
	out, err := t.run(ctx, a, tc, call.Input)
	if call.Name == "remember" || call.Name == "forget" || call.Name == "memory_search" {
		// Memory content is personal: never put a fact or search query in logs.
		a.log.Info("tool", "name", call.Name, "took", time.Since(start).Round(time.Millisecond), "err", err)
	} else {
		a.log.Info("tool", "name", call.Name, "input", string(call.Input), "took", time.Since(start).Round(time.Millisecond), "err", err)
	}
	if err != nil {
		res.Content, res.IsError = "error: "+err.Error(), true
		return res
	}
	b, err := json.Marshal(out)
	if err != nil {
		res.Content, res.IsError = "error: "+err.Error(), true
		return res
	}
	if len(b) > maxToolPayload {
		b = append(b[:maxToolPayload], []byte(fmt.Sprintf("… (truncated, %d bytes total)", len(b)))...)
	}
	res.Content = string(b)
	return res
}

func externalAutomationTool(name string) bool {
	if strings.HasPrefix(name, "kino_") || strings.HasPrefix(name, "list_") {
		return false
	}
	switch name {
	case "get_weather", "get_rates", "email_search", "email_read", "calendar_list", "calendar_free_slots", "set_reminder", "track_followup", "task_update", "use_connector":
		return false
	default:
		return true
	}
}

// historyMessages converts stored turns into alternating user/assistant messages,
// merging consecutive turns of the same role (the API requires alternation).
func historyMessages(h []store.Turn) []claude.Message {
	if len(h) > historyForLLM {
		h = h[len(h)-historyForLLM:]
	}
	var out []claude.Message
	for _, t := range h {
		if len(out) == 0 && t.Role != "user" {
			continue // must start with a user message
		}
		if n := len(out); n > 0 && out[n-1].Role == t.Role {
			out[n-1].Content[0].Text += "\n" + t.Text
			continue
		}
		out = append(out, claude.Message{Role: t.Role, Content: []claude.Block{{Type: "text", Text: t.Text}}})
	}
	// The new user message is appended by the caller, so history must end with assistant.
	if n := len(out); n > 0 && out[n-1].Role == "user" {
		out = out[:n-1]
	}
	return out
}

// SplitBubbles splits a reply on "---" lines into separate iMessage bubbles.
func SplitBubbles(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, "\n---") {
		part = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "---"))
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return []string{strings.TrimSpace(s)}
	}
	return out
}

func (a *Agent) computerLine(handle string) string {
	if a.computer == nil {
		return ""
	}
	list := a.computer.List(handle)
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nКомпьютеры, которыми ты можешь управлять для этого человека (computer_task):")
	for _, c := range list {
		state := "не в сети"
		switch {
		case c.Busy:
			state = "в сети, сейчас выполняет задачу"
		case c.Online:
			state = "в сети"
		}
		osName := map[string]string{"mac": "Mac", "windows": "Windows"}[c.OS]
		fmt.Fprintf(&b, "\n- «%s» %s — %s", c.Name, osName, state)
	}
	return b.String()
}
