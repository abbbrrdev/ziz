package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/rich"
)

// CommunityActions is implemented by app (задача 53): Create registers an
// existing Telegram group (msg's GroupID) as a catalog entry, Find reads the
// catalog by topic+city only (никогда память человека), ByGroup resolves a
// complaint filed from inside the community's own group without the model
// needing to know its opaque id, and Report files a complaint through the
// existing operator ticket queue and may hide the entry once
// internal/communities' report threshold is reached.
type CommunityActions interface {
	Create(ctx context.Context, owner string, msg *group.Message, topic, city, title, description, rules string, public bool) (communities.Community, error)
	Find(ctx context.Context, topic, city string) []communities.Community
	ByGroup(ctx context.Context, groupID string) (communities.Community, bool)
	Report(ctx context.Context, owner, communityID, reason string) error
}

var errNoCommunities = errors.New("[internal note — do not quote, reply in the user's language] communities are off (requires ZIZ_COMMUNITIES=on)")

// errNo18 is returned verbatim (not as an internal note) — the model must
// relay this exact ask to the person, then call again with age_18_confirmed
// only after an explicit yes.
var errNo18 = errors.New("сначала явно спроси: «тебе есть 18?» — и вызови это снова с age_18_confirmed=true только после ответа «да»")

func (a *Agent) SetCommunityActions(actions CommunityActions, topics []string) {
	a.communities = actions
	if _, exists := a.toolIndex["community_create"]; !exists {
		for _, t := range communityTools(topics) {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

func communityTools(topics []string) []tool {
	topicList := strings.Join(topics, ", ")
	return []tool{
		{
			def: claude.Tool{
				Name: "community_create",
				Description: "Зарегистрировать уже существующую Telegram-группу как сообщество по интересам (не знакомства, не подбор человека под человека). " +
					"Вызывай ТОЛЬКО сообщением внутри этой группы — Ziz не умеет сам создавать Telegram-группы, человек создаёт группу сам и добавляет туда Ziz. " +
					"Доступные темы: " + topicList + ". Сначала явно спроси «тебе есть 18?» и передавай age_18_confirmed=true только после явного «да» в этом же сообщении. " +
					"public=true делает сообщество видимым через community_find всем, кто ищет по теме и городу; иначе оно остаётся приватным. " +
					"Ссылку-приглашение сервер постарается выпустить сам (нужны права админа у Ziz в группе); если не получится — явно попросит человека прислать ссылку из настроек группы самому.",
				InputSchema: schema(`{"type":"object","required":["topic","city","title","age_18_confirmed"],"properties":{
					"topic":{"type":"string"},
					"city":{"type":"string"},
					"title":{"type":"string","description":"название сообщества, видно гостям"},
					"description":{"type":"string","description":"короткое описание темы/формата"},
					"rules":{"type":"string","description":"правила, например «18+, уважайте друг друга, без спама»"},
					"public":{"type":"boolean","description":"true — показывать в каталоге community_find"},
					"age_18_confirmed":{"type":"boolean"}
				}}`),
			},
			run: runCommunityCreate,
		},
		{
			def: claude.Tool{
				Name: "community_find",
				Description: "Показать каталог публичных сообществ по теме и/или городу (карточкой со ссылкой-приглашением). " +
					"Это НЕ подбор людей 1-на-1 — если человек просит познакомить его с кем-то конкретным, этим инструментом не поможешь, откажи и предложи сообщество по интересам. " +
					"Сначала явно спроси «тебе есть 18?» и передавай age_18_confirmed=true только после явного «да».",
				InputSchema: schema(`{"type":"object","required":["age_18_confirmed"],"properties":{
					"topic":{"type":"string","description":"тема, например «футбол»; можно не указывать — тогда любая"},
					"city":{"type":"string","description":"город; можно не указывать — тогда любой"},
					"age_18_confirmed":{"type":"boolean"}
				}}`),
			},
			run: runCommunityFind,
		},
		{
			def: claude.Tool{
				Name: "community_report",
				Description: "Пожаловаться на сообщество (нарушение правил, спам, обман). Заводит обычную заявку оператору — не раскрывает телефоны или аккаунты участников, только то, что видно в самой группе. " +
					"Если сообщение идёт из самой группы сообщества — community_id можно не передавать, подхватится само.",
				InputSchema: schema(`{"type":"object","required":["reason"],"properties":{
					"community_id":{"type":"string"},
					"reason":{"type":"string"}
				}}`),
			},
			run: runCommunityReport,
		},
	}
}

func runCommunityCreate(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.communities == nil {
		return nil, errNoCommunities
	}
	var p struct {
		Topic, City, Title, Description, Rules string
		Public                                 bool
		Age18Confirmed                         bool `json:"age_18_confirmed"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if tc.group == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] this must be called from inside the Telegram group the person created and added Ziz to — explain that Ziz cannot create a group itself")
	}
	if !p.Age18Confirmed {
		return nil, errNo18
	}
	c, err := a.communities.Create(ctx, tc.handle, tc.group, strings.TrimSpace(p.Topic), strings.TrimSpace(p.City), strings.TrimSpace(p.Title), strings.TrimSpace(p.Description), strings.TrimSpace(p.Rules), p.Public)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"community_id": c.ID, "topic": c.Topic, "city": c.City, "title": c.Title, "public": c.Public}
	if c.InviteLink != "" {
		out["invite_link"] = c.InviteLink
	} else {
		out["note"] = "[internal note — do not quote, reply in the user's language] no invite link yet — either make Ziz an admin of this group with the invite-users right and ask again, or the owner can paste a link they generate themselves in Telegram's own group settings"
	}
	return out, nil
}

func runCommunityFind(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.communities == nil {
		return nil, errNoCommunities
	}
	var p struct {
		Topic, City    string
		Age18Confirmed bool `json:"age_18_confirmed"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if !p.Age18Confirmed {
		return nil, errNo18
	}
	found := a.communities.Find(ctx, strings.TrimSpace(p.Topic), strings.TrimSpace(p.City))
	var withLink []communities.Community
	for _, c := range found {
		if c.InviteLink != "" {
			withLink = append(withLink, c)
		}
	}
	if len(withLink) == 0 {
		return map[string]any{"communities": []any{}}, nil
	}
	if len(withLink) == 1 || a.rich == nil {
		out := make([]any, 0, len(withLink))
		for _, c := range withLink {
			out = append(out, communityOut(c, true))
		}
		return map[string]any{"communities": out}, nil
	}
	if len(withLink) > 8 {
		withLink = withLink[:8]
	}
	items := make([]rich.Option, 0, len(withLink))
	out := make([]any, 0, len(withLink))
	for _, c := range withLink {
		items = append(items, rich.Option{Title: c.Title, Subtitle: fmt.Sprintf("%s · %s\n%s", c.Topic, c.City, c.Rules), URL: c.InviteLink})
		out = append(out, communityOut(c, false))
	}
	if err := a.rich.ShowOptions(ctx, tc.handle, nil, rich.Options{Title: "Сообщества по интересам", Items: items}); err != nil {
		if errors.Is(err, rich.ErrAlreadyShown) {
			return map[string]any{"shown": false, "note": "[internal note — do not quote, reply in the user's language] card already shown; wait for their choice"}, nil
		}
		return nil, err
	}
	return map[string]any{"shown": true, "communities": out}, nil
}

// communityOut never includes InviteLink unless withLink is true — that's
// the single-result case, or richer cards being unavailable at all
// (a.rich == nil, e.g. ZIZ_BUTTONS off), where the link is spoken as plain
// text like any other server-built URL (see internal/agent/sites.go's
// site_preview_styles for the same fallback shape). When a card was shown
// successfully, the link already lives there as the item's URL and must
// not be retyped by the model.
func communityOut(c communities.Community, withLink bool) map[string]any {
	out := map[string]any{"community_id": c.ID, "topic": c.Topic, "city": c.City, "title": c.Title}
	if c.Description != "" {
		out["description"] = c.Description
	}
	if c.Rules != "" {
		out["rules"] = c.Rules
	}
	if withLink {
		out["invite_link"] = c.InviteLink
	}
	return out
}

func runCommunityReport(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.communities == nil {
		return nil, errNoCommunities
	}
	var p struct {
		CommunityID, Reason string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Reason) == "" {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] reason is required")
	}
	id := strings.TrimSpace(p.CommunityID)
	if id == "" {
		if tc.group == nil {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] community_id is required outside the community's own group")
		}
		c, ok := a.communities.ByGroup(ctx, tc.group.GroupID)
		if !ok {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] this group isn't registered as a community")
		}
		id = c.ID
	}
	if err := a.communities.Report(ctx, tc.handle, id, strings.TrimSpace(p.Reason)); err != nil {
		return nil, err
	}
	return map[string]any{"status": "ok"}, nil
}
