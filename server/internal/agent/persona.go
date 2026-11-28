package agent

import (
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent/prompts"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/store"
)

// promptModule is one skill's slice of the static system prompt: a markdown
// file (English; example replies to a person or a business stay in
// Russian, marked "example tone" — see docs/architecture/agent.md), a
// predicate for whether this Agent has the capability wired at all (a
// ZIZ_* flag, in practice — these mirror the nil-checks tools.go/agent.go
// already use to decide whether to register the module's tools), and the
// tool names it owns, so a disabled module's tools are never offered to
// the model either (see toolsFor in agent_handle.go).
type promptModule struct {
	id      string
	file    string
	enabled func(a *Agent) bool
	tools   []string
}

// promptModules is intentionally a fixed, hand-written order (not e.g.
// sorted by id): core always comes first, and the rest stay in a stable
// order so the cached prefix a provider sees is byte-identical across
// messages from the same person (see internal/claude.CacheControl) and so
// a diff of this file reads as "add one module", not "reshuffle the list".
var promptModules = []promptModule{
	{id: "documents", file: "documents.md", enabled: func(a *Agent) bool { return a.docs != nil },
		tools: []string{"doc_create", "doc_update", "doc_get", "doc_find", "doc_list", "doc_delete", "doc_photos", "doc_generate"}},
	{id: "kino", file: "kino.md", enabled: func(a *Agent) bool { return true },
		tools: []string{"ticketon_movies", "ticketon_sessions"}},
	{id: "kino_booking", file: "kino_booking.md", enabled: func(a *Agent) bool { return a.ticketonBooking != nil },
		tools: []string{"ticketon_seats", "ticketon_login", "ticketon_reserve_seat"}},
	{id: "events", file: "events.md", enabled: func(a *Agent) bool { return true },
		tools: []string{"kino_events", "kino_event_sessions"}},
	{id: "reminders", file: "reminders.md", enabled: func(a *Agent) bool { return true },
		tools: []string{"set_reminder", "list_reminders", "cancel_reminder"}},
	{id: "weather", file: "weather.md", enabled: func(a *Agent) bool { return true },
		tools: []string{"get_weather", "get_rates"}},
	{id: "briefing", file: "briefing.md", enabled: func(a *Agent) bool { return a.briefingSender != nil },
		tools: []string{"set_briefing", "send_briefing_now", "briefing_offered"}},
	{id: "memory", file: "memory.md", enabled: func(a *Agent) bool { return true },
		tools: []string{"remember", "forget", "memory_search"}},
	{id: "mydata", file: "mydata.md", enabled: func(a *Agent) bool { return a.myData != nil },
		tools: []string{"my_data"}},
	{id: "birthdays_gifts", file: "birthdays_gifts.md", enabled: func(a *Agent) bool { return a.people != nil },
		tools: []string{"remember_birthday", "list_birthdays", "gift_ideas", "split_bill", "import_google_birthdays"}},
	{id: "flowers", file: "flowers.md", enabled: func(a *Agent) bool { return a.people != nil && a.places != nil },
		tools: []string{"order_flowers"}},
	{id: "google", file: "google.md", enabled: func(a *Agent) bool {
		return a.google != nil || a.calendar != nil || a.gtasks != nil || a.classroom != nil
	}, tools: []string{
		"connect_email", "email_search", "email_read", "email_draft_reply", "email_send_draft", "email_disconnect", "set_mail_notify",
		"connect_calendar", "calendar_list", "calendar_free_slots", "calendar_add_event", "calendar_update_event", "calendar_delete_event",
		"connect_tasks", "tasks_list", "tasks_add", "tasks_done",
		"connect_classroom", "classroom_assignments",
	}},
	{id: "platonus", file: "platonus.md", enabled: func(a *Agent) bool { return a.platonus != nil },
		tools: []string{"platonus_connect", "platonus_status", "platonus_disconnect"}},
	{id: "tasks_followups", file: "tasks_followups.md", enabled: func(a *Agent) bool { return a.tasks != nil },
		tools: []string{"task_create", "task_update", "task_list", "task_get", "task_cancel", "task_done", "track_followup", "list_followups", "close_followup", "set_proactive"}},
	{id: "forward", file: "forward.md", enabled: func(a *Agent) bool { return true }},
	{id: "operator", file: "operator.md", enabled: func(a *Agent) bool { return a.tickets != nil },
		tools: []string{"escalate_to_human"}},
	{id: "connectors", file: "connectors.md", enabled: func(a *Agent) bool { return a.connectors != nil },
		tools: []string{"connect_notion", "connect_github", "connect_mcp", "connect_oauth_mcp", "list_connectors", "disconnect_connector", "use_connector"}},
	{id: "web_search", file: "web_search.md", enabled: func(a *Agent) bool { return a.hasWebSearch }},
	{id: "flights", file: "flights.md", enabled: func(a *Agent) bool { return a.flights != nil },
		tools: []string{"flight_search"}},
	{id: "watch", file: "watch.md", enabled: func(a *Agent) bool { return a.watches != nil },
		tools: []string{"watch_create", "watch_list", "watch_cancel"}},
	{id: "helpers", file: "helpers.md", enabled: func(a *Agent) bool { return a.helperActions != nil },
		tools: []string{"helper_create", "helper_list", "helper_pause", "helper_delete", "helper_log"}},
	{id: "bookings_outreach", file: "bookings_outreach.md", enabled: func(a *Agent) bool { return a.outreach != nil },
		tools: []string{"find_places", "contact_business", "business_reply", "close_business_chat", "request_quotes", "rfq_status", "rfq_choose", "rfq_cancel"}},
	{id: "live_calls", file: "live_calls.md", enabled: func(a *Agent) bool { return a.liveCalls != nil },
		tools: []string{"live_call_business"}},
	{id: "calls", file: "calls.md", enabled: func(a *Agent) bool { return a.caller != nil || a.holdCaller != nil },
		tools: []string{"call_business", "set_my_phone", "call_me", "hold_for_me"}},
	{id: "computers", file: "computers.md", enabled: func(a *Agent) bool { return a.computer != nil },
		tools: []string{"computer_task", "computer_stop"}},
	{id: "recipes", file: "recipes.md", enabled: func(a *Agent) bool { return a.recipes != nil },
		tools: []string{"catalog_recipes", "preview_recipe", "publish_recipe", "unpublish_recipe", "create_recipe", "list_recipes", "toggle_recipe", "delete_recipe", "update_recipe", "share_recipe", "import_recipe"}},
	{id: "browser", file: "browser.md", enabled: func(a *Agent) bool { return a.browser != nil },
		tools: []string{"web_task", "web_task_stop"}},
	{id: "boardgames", file: "boardgames.md", enabled: func(a *Agent) bool { return a.boardgames != nil },
		tools: []string{"boardgame_meetup_create", "boardgame_meetup_summary", "boardgame_meetup_choose"}},
	{id: "communities", file: "communities.md", enabled: func(a *Agent) bool { return a.communities != nil },
		tools: []string{"community_create", "community_find", "community_report"}},
}

// moduleText caches each module's (and core's) markdown content, trimmed of
// its trailing newline — embed.FS content never changes at runtime, so
// reading it once at package init and panicking on an I/O error (which
// would mean a broken build, not a runtime condition) is simpler than
// plumbing an error return through every call site.
var (
	core        = mustLoadPrompt("core.md")
	moduleTexts = loadModuleTexts()
)

func mustLoadPrompt(file string) string {
	b, err := prompts.Files.ReadFile(file)
	if err != nil {
		panic("agent/prompts: " + file + ": " + err.Error())
	}
	return strings.TrimRight(string(b), "\n")
}

func loadModuleTexts() map[string]string {
	out := make(map[string]string, len(promptModules))
	for _, m := range promptModules {
		out[m.id] = mustLoadPrompt(m.file)
	}
	return out
}

// SkillGate reports whether handle has personally enabled moduleID, for the
// subset of promptModules that have a corresponding mobile skill toggle
// (internal/mobileapi, задача 48) — wired by *app via SetSkillGate once
// ZIZ_MOBILE is on. A nil gate (ziz chat, tests, mobile disabled) leaves
// every globally-available module enabled: there is nothing to personally
// toggle yet.
type SkillGate func(handle, moduleID string) bool

// SetSkillGate wires the mobile app's per-person skill toggles into the
// system prompt and the tool list — see promptModule and toolsFor.
func (a *Agent) SetSkillGate(g SkillGate) { a.skillGate = g }

func (a *Agent) skillEnabled(handle string, m promptModule) bool {
	if !m.enabled(a) {
		return false
	}
	return a.skillGate == nil || a.skillGate(handle, m.id)
}

// staticPrompt is core plus every module handle currently has access to
// (flags/wiring AND their own mobile toggle), in promptModules' fixed
// order. It is the same for every message from handle until their
// capabilities change, which is exactly what makes it worth caching as its
// own prefix block — see buildSystemBlocks.
func (a *Agent) staticPrompt(handle string) string {
	var b strings.Builder
	b.WriteString(core)
	for _, m := range promptModules {
		if !a.skillEnabled(handle, m) {
			continue
		}
		b.WriteString("\n\n")
		b.WriteString(moduleTexts[m.id])
	}
	return b.String()
}

// disabledTools is every tool name belonging to a module handle does not
// currently have access to — used by toolsFor (agent_handle.go) to keep a
// disabled skill's tools out of the request the model actually sees, not
// just out of the prompt text.
func (a *Agent) disabledTools(handle string) map[string]bool {
	var out map[string]bool
	for _, m := range promptModules {
		if len(m.tools) == 0 || a.skillEnabled(handle, m) {
			continue
		}
		if out == nil {
			out = make(map[string]bool)
		}
		for _, name := range m.tools {
			out[name] = true
		}
	}
	return out
}

// dynamicPrompt is the part of the system prompt that changes on every
// message — current time, the person's city, their briefing status, open
// business conversations, remembered facts — appended as a separate,
// uncached block after the static one (see buildSystemBlocks). knownCity is
// empty when Ziz doesn't know the person's city yet.
func dynamicPrompt(u store.User, now time.Time, knownCity, defaultCity string, chats []outreach.Thread) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Now: %s (%s).", now.Format("Monday, 2006-01-02 15:04"), now.Location())
	if knownCity != "" {
		fmt.Fprintf(&b, "\nThe person's city: %s (remembered). If they say they've moved or are currently in another city, call set_city.", knownCity)
	} else {
		fmt.Fprintf(&b, "\nThe person's city is not yet KNOWN. Never ask for the city as a separate question. Rules:"+
			"\n- If the city is clear from the message (a name, a landmark, a district, a cinema) — call set_city right away and answer for that city."+
			"\n- If it isn't clear but a city is needed (movies, places) — answer for %s and note that in passing in the reply, "+
			"for example (example tone): «Вот что идёт в %s 🎬 … (если ты в другом городе — просто напиши какой)». Don't turn this into a question."+
			"\n- If the person shared their location — the system has already determined the city, just use it.", defaultCity, inCity(defaultCity))
	}
	switch {
	case u.BriefingTime != "":
		fmt.Fprintf(&b, "\nThe morning briefing is on for %s (weather, air, exchange rate, today's reminders).", u.BriefingTime)
	case !u.BriefingOffered:
		b.WriteString("\nYou haven't offered the morning briefing yet (set_briefing). If the moment is right (not the first message " +
			"and not in the middle of another request) — offer it once, briefly and in passing, not as a separate question. " +
			"Whether the person agrees or not, call briefing_offered right after, so you stop offering it.")
	}
	if len(chats) > 0 {
		b.WriteString("\n\nOpen conversations with businesses:")
		for _, t := range chats {
			fmt.Fprintf(&b, "\n- %s · %s · goal: %s", t.ID, t.Business, t.Purpose)
			msgs := t.Messages
			if len(msgs) > 6 {
				msgs = msgs[len(msgs)-6:]
			}
			for _, m := range msgs {
				who := "you"
				if m.From == outreach.FromBusiness {
					who = "business"
				}
				fmt.Fprintf(&b, "\n    %s %s: %s", m.At.In(now.Location()).Format("15:04"), who, m.Text)
			}
			if t.Waiting() {
				b.WriteString("\n    (waiting on the business's reply)")
			}
		}
	}
	if len(u.Facts) > 0 {
		b.WriteString("\n\nWhat you remember about the person:\n")
		for _, f := range u.Facts {
			b.WriteString("- " + f + "\n")
		}
	} else {
		b.WriteString("\n\nYou don't know anything about the person yet — this is the first meeting: say hello, introduce yourself as Ziz, and casually ask their name.")
	}
	return b.String()
}

// buildSystemBlocks is the one place Handle/Advance/Wake turn a person's
// state into what the model actually sees: a cacheable static prefix (core
// + their enabled modules — see staticPrompt) and a dynamic suffix (time,
// city, briefing status, open business chats, remembered facts, plus
// extra — whatever per-caller lines like peopleLine/computerLine/tasksLine
// add) as a SEPARATE, uncached block. Splitting them this way, with the
// static part always first, is what lets a provider that supports prompt
// caching (internal/claude.CacheControl) actually reuse that prefix across
// a person's messages instead of invalidating the cache on every single
// one because the timestamp inside it changed.
func (a *Agent) buildSystemBlocks(handle string, u store.User, now time.Time, knownCity, defaultCity string, chats []outreach.Thread, extra string) []claude.Block {
	return []claude.Block{
		{Type: "text", Text: a.staticPrompt(handle), CacheControl: &claude.CacheControl{Type: "ephemeral"}},
		{Type: "text", Text: dynamicPrompt(u, now, knownCity, defaultCity, chats) + extra},
	}
}

// inCity gives the prepositional form for the common cases ("в Астане").
func inCity(name string) string {
	switch name {
	case "Астана":
		return "Астане"
	case "Караганда":
		return "Караганде"
	case "Алматы", "Актобе", "Тараз", "Шымкент", "Павлодар", "Семей", "Атырау", "Костанай":
		return name
	default:
		return name
	}
}
