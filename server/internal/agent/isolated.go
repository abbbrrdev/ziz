package agent

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/gov"
	"github.com/rauan/ziz/internal/usage"
)

// IsolatedAnswer runs one tool-enabled turn for a service request that
// isn't part of anyone's real conversation — задача "desktop ux round 4"
// п.1/2: computer_task's content-prep step needs the agent's own tools
// (weather, rates, web search, and the owner's personal tools when known),
// but must never read the handle's past chat history, never run memory
// retrieval, and never write this exchange into their history or memory —
// a service call like this would otherwise silently show up in a person's
// real conversation/memory as something they never said.
//
// handle == "" means an unlinked device: there's no person to scope
// personal tools to (mail, calendar, my_data, …), so only tools that need
// no identity at all are offered — weather, rates, web search. Preparing
// content never required an Owner in the first place.
func (a *Agent) IsolatedAnswer(ctx context.Context, handle, text string) (string, error) {
	ctx = usage.With(ctx, cmp.Or(handle, "desktop"), usage.FeatureChat)
	now := a.now().In(a.loc)
	tc := toolCtx{handle: handle, city: a.defaultCity, now: now, userText: text, toolsOverride: isolatedToolDefs(a.toolDefs, handle != "")}
	if handle != "" {
		// A known person's own city (read-only profile lookup) — never
		// their history or memory — so "weather" without a city still
		// resolves to where they actually are.
		if u := a.store.User(handle, a.defaultCity); u.City != 0 {
			tc.city = u.City
		}
	}
	system := []claude.Block{{Type: "text", Text: isolatedSystemPrompt}}
	msgs := []claude.Message{claude.UserText(text)}
	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(gov.RedactSensitive(reply)), nil
}

const isolatedSystemPrompt = `Это разовый служебный запрос, не сообщение в чате: истории этого обмена не существует, ни ты, ни человек её не увидите снова. Используй инструменты, чтобы получить реальные факты (погода, курс, поиск и т.п.), и ответь готовым текстом без приветствий, вступления, вопросов и пояснений — только само содержание, которое попросили подготовить. Не хватает данных и инструменты их не дают — коротко скажи об этом, не выдумывай и не угадывай.`

// isolatedToolDefs narrows the tool list IsolatedAnswer offers: computer_task
// is always excluded (a content-prep turn must never recurse into another
// desktop task), and personal is false (no handle) further restricts it to
// genericToolAllowed only.
func isolatedToolDefs(all []claude.Tool, personal bool) []claude.Tool {
	return slices.DeleteFunc(slices.Clone(all), func(t claude.Tool) bool {
		if t.Name == "computer_task" {
			return true
		}
		return !personal && !genericToolAllowed(t.Name)
	})
}

// genericToolAllowed is задача "desktop ux round 4" п.1: content prep for
// an unlinked device (no Owner) may use only tools that need no personal
// identity at all — weather, exchange rates, and web search (an MCP server
// named "search", exposed as "search__<tool>" — see mcpTools).
func genericToolAllowed(name string) bool {
	if strings.HasPrefix(strings.ToLower(name), "search__") {
		return true
	}
	switch name {
	case "get_weather", "get_rates":
		return true
	default:
		return false
	}
}
