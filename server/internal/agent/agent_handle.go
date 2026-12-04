package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/gov"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/usage"
)

// langReminder is a short, high-salience nudge added as its own system
// block right before the model answers. persona.go already says to match
// the last message's language, but that one line competes with a large,
// mostly-English prompt for attention — a dedicated block right before the
// reply is a much stronger, more consistent signal than hoping the model
// notices a buried instruction. It deliberately names no specific
// language and no closed list of languages: Ziz answers in whatever
// language the person's last message used, Russian/Kazakh/English or
// anything else. It also calls out tool error text by name: many tool
// errors and hints are hardcoded in Russian (see errNo* vars and the
// show_options success/failure "note" across internal/agent), and without
// this the model sometimes drifted into Russian while paraphrasing one of
// those even when the person wrote in English or Chinese.
func langReminder() claude.Block {
	return claude.Block{Type: "text", Text: "Reply in the exact same language as the person's very last message — whatever language that is, even one not mentioned anywhere else in these instructions — regardless of what language the rest of this prompt, the earlier conversation, or any tool result/error text is written in. This covers every message to the person without exception: a refusal, an error you're explaining in your own words, a clarifying question, and a yes/no confirmation. A tool's error text is Russian only because that's this codebase's internal language — never let it pull your reply's language with it; translate the meaning, not the words."}
}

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
	system := []claude.Block{
		{Type: "text", Text: groupSystemPrompt(message, now, known.Name, def.Name), CacheControl: &claude.CacheControl{Type: "ephemeral"}},
		langReminder(),
	}
	if meetupAllowed(a, tc) {
		system = append(system, claude.Block{Type: "text", Text: mustLoadPrompt("meetup.md")})
	}
	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return nil, err
	}
	reply = strings.TrimSpace(reply)
	t := claude.TurnFrom(ctx)
	if t.CardFinal() {
		reply = "" // the card is the answer; no «список уже выше» after it
	}
	historyText, sendReply := reply, true
	if reply == "" {
		if t.CardShown() {
			historyText, sendReply = t.CardSummary(), false
		} else {
			reply = "👍"
			historyText = reply
		}
	}
	if err := a.store.AppendHistory(message.GroupID,
		store.Turn{Role: "user", Text: message.Author.Name + ": " + message.Text, At: now},
		store.Turn{Role: "assistant", Text: historyText, At: a.now()},
	); err != nil {
		a.log.Warn("save group history", "err", err)
	}
	a.log.Info("group answered", "group", message.GroupID, "author", message.Author.ID)
	if !sendReply {
		return nil, nil
	}
	return SplitBubbles(reply), nil
}

// Handle processes one message from `handle` and returns the replies to send
// (Ziz may answer with several short bubbles).
func (a *Agent) Handle(ctx context.Context, handle, text string) ([]string, error) {
	ctx = usage.With(ctx, handle, usage.FeatureChat)
	text = gov.RedactSensitive(text)
	now := a.now().In(a.loc)
	ctx = claude.WithTurn(ctx) // routing state for all model calls of this message

	// Language detection runs before anything else returns early — see
	// docs/tasks/52-i18n.md §3: the handful of direct, non-model replies
	// below (/reset, forget-all, forget-this) need a language too.
	lang, err := a.store.DetectAndUpdateLang(handle, text)
	if err != nil {
		a.log.Warn("lang: detect", "err", err)
	}

	if cmd := strings.ToLower(strings.TrimSpace(text)); cmd == "/reset" || cmd == "/сброс" {
		if err := a.store.ResetHistory(handle); err != nil {
			return nil, err
		}
		return []string{i18n.T(lang, "agent.reset_done")}, nil
	}
	if a.memory != nil {
		if forgetAllCommand(text) {
			if err := a.memory.ForgetAll(handle); err != nil {
				return nil, err
			}
			if err := a.store.ForgetPersonal(handle); err != nil {
				return nil, err
			}
			return []string{i18n.T(lang, "agent.forget_all_done")}, nil
		}
		if forgetThisCommand(text) {
			fact, found, err := a.memory.ForgetLatest(handle)
			if err != nil {
				return nil, err
			}
			if !found {
				return []string{i18n.T(lang, "agent.forget_this_not_found")}, nil
			}
			if _, err := a.store.Forget(handle, fact.Text); err != nil {
				return nil, err
			}
			return []string{i18n.T(lang, "agent.forget_this_done")}, nil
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

	system := a.buildSystemBlocks(handle, u, now, known.Name, def.Name, a.outreach.Active(handle), a.peopleLine(handle)+a.computerLine(handle)+a.tasksLine(handle))
	system = append(system, langReminder())
	if context := a.memoryContext(ctx, handle, text); context != "" {
		system = append(system, claude.Block{Type: "text", Text: context})
	}

	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return nil, err
	}
	reply = strings.TrimSpace(gov.RedactSensitive(reply))
	t := claude.TurnFrom(ctx)
	if t.CardFinal() {
		reply = "" // the card is the answer; no «список уже выше» after it
	}
	historyText, sendReply := reply, true
	if reply == "" {
		if t.CardShown() {
			historyText, sendReply = t.CardSummary(), false
		} else {
			reply = "👍"
			historyText = reply
		}
	}
	if t != nil {
		model := "cloud"
		if !t.Cloud && t.Local > 0 {
			model = "local"
		}
		a.log.Info("answered", "handle", handle, "model", model, "steps", t.Steps, "local_steps", t.Local, "escalated", t.Reason)
	}
	if err := a.store.AppendHistory(handle,
		store.Turn{Role: "user", Text: text, At: now},
		store.Turn{Role: "assistant", Text: historyText, At: a.now()},
	); err != nil {
		a.log.Warn("save history", "err", err)
	}
	if !isForgetRequest(text) {
		a.indexMemory(ctx, handle,
			memory.Record{Role: "user", Text: text, At: now},
			memory.Record{Role: "assistant", Text: historyText, At: a.now()},
		)
	}
	if !sendReply {
		return nil, nil
	}
	return SplitBubbles(reply), nil
}

// runConversation runs the tool-use loop for one exchange and returns the
// model's final text reply, unprocessed (no 👍 fallback, not yet
// bubble-split or recorded to history — callers with different reply
// semantics, namely Handle and Advance, do that themselves). msgs must
// already end with the new message to answer.
func (a *Agent) runConversation(ctx context.Context, tc toolCtx, system []claude.Block, msgs []claude.Message) (string, error) {
	placeSearches := 0
	for step := 0; ; step++ {
		if step == maxSteps {
			return "Что-то я закопался 😅 Давай попробуем ещё раз чуть проще?", nil
		}
		defs := a.toolsFor(tc.handle)
		if !meetupAllowed(a, tc) {
			defs = withoutMeetupTools(defs)
		}
		switch {
		case tc.toolsOverride != nil:
			defs = tc.toolsOverride
		case tc.group != nil:
			defs = groupToolDefs(defs)
		case tc.elder != nil:
			defs = elderToolDefs(defs)
		}
		if placeSearches >= 4 {
			defs = slices.DeleteFunc(slices.Clone(defs), func(t claude.Tool) bool { return t.Name == "find_places" })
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
				if b.Name == "find_places" {
					if placeSearches >= 4 {
						results = append(results, claude.Block{Type: "tool_result", ToolUseID: b.ID, IsError: true, Content: "[internal note — do not quote] place search limit reached; use search__web_search if available, otherwise honestly report that you cannot find verified results"})
						continue
					}
					placeSearches++
				}
				results = append(results, a.runTool(ctx, tc, b))
			}
		}
		msgs = append(msgs, claude.Message{Role: "user", Content: results})
	}
}

// toolsFor is a.toolDefs with any tool belonging to a module handle doesn't
// currently have (see promptModule and disabledTools in persona.go) removed
// — a personally disabled skill's tool is never even offered to the model,
// not just left out of the prompt text.
func (a *Agent) toolsFor(handle string) []claude.Tool {
	disabled := a.disabledTools(handle)
	if a.liveCalls != nil {
		if disabled == nil {
			disabled = map[string]bool{}
		}
		disabled["call_business"] = true
	}
	if a.liveCalls != nil && a.skillGate != nil && !a.skillGate(handle, "live_calls") {
		if disabled == nil {
			disabled = map[string]bool{}
		}
		disabled["live_call_business"] = true
	}
	if len(disabled) == 0 {
		return a.toolDefs
	}
	out := make([]claude.Tool, 0, len(a.toolDefs))
	for _, t := range a.toolDefs {
		if !disabled[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

func (a *Agent) runTool(ctx context.Context, tc toolCtx, call claude.Block) claude.Block {
	res := claude.Block{Type: "tool_result", ToolUseID: call.ID}
	if a.liveCalls != nil && call.Name == "call_business" {
		res.Content, res.IsError = "Use live_call_business for business calls", true
		return res
	}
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
	out, err := a.invoke(ctx, tc, call.Name, t, call.Input)
	if strings.HasPrefix(call.Name, "meetup_") {
		a.log.Info("tool", "name", call.Name, "took", time.Since(start).Round(time.Millisecond), "failed", err != nil)
	} else if call.Name == "remember" || call.Name == "forget" || call.Name == "memory_search" || call.Name == "live_call_business" {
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
		if part != "" && (len(out) == 0 || !duplicateBubble(out[len(out)-1], part)) {
			out = append(out, trimSearchRetryQuestion(part))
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
	b.WriteString("\n\nComputers you can operate for this person (computer_task):")
	for _, c := range list {
		state := "offline"
		switch {
		case c.Busy:
			state = "online, currently running a task"
		case c.Online:
			state = "online"
		}
		osName := map[string]string{"mac": "Mac", "windows": "Windows"}[c.OS]
		fmt.Fprintf(&b, "\n- \"%s\" %s — %s", c.Name, osName, state)
	}
	return b.String()
}
