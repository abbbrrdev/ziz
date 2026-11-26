package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

// BoardgameActions is implemented by app (задача 50): it composes a native
// group poll (internal/group) and/or a link page (internal/sites, Kind
// "meetup") behind the plain internal/boardgames record, and merges
// whichever of the two a given meetup actually used into one Summary. msg
// is the triggering group message (nil in a personal chat) — Create needs
// it to post a native poll the same way create_poll (group.go) does.
type BoardgameActions interface {
	Create(ctx context.Context, owner string, msg *group.Message, notes string, options []boardgames.Option, wantLink bool) (BoardgameCreated, error)
	Summary(ctx context.Context, owner, meetupID string) (boardgames.Summary, error)
	// Choose closes the group poll too when msg is the group it lives in;
	// called from a personal chat (msg nil), it still settles the meetup and
	// the link page, just not the poll's own open/closed state.
	Choose(ctx context.Context, owner string, msg *group.Message, meetupID, option string) (boardgames.Meetup, error)
}

// BoardgameCreated is Create's result: the meetup record plus whichever
// delivery URLs/ids app actually set up for it.
type BoardgameCreated struct {
	Meetup boardgames.Meetup
	URL    string // "" unless a link page was created
}

func (a *Agent) SetBoardgameActions(actions BoardgameActions) {
	a.boardgames = actions
	// Same reasoning as SetSitesActions: an optional feature's tool
	// definitions must be absent, not just backed by a nil check, when
	// ZIZ_BOARDGAMES is off — a nil implementation alone isn't a feature flag
	// once the model has already been offered the tool.
	if _, exists := a.toolIndex["boardgame_meetup_create"]; !exists {
		for _, t := range boardgameTools() {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

var errNoBoardgames = errors.New("[internal note — do not quote, reply in the user's language] gathering-coordination tools are off (requires ZIZ_BOARDGAMES=on)")

func boardgameTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "boardgame_meetup_create",
				Description: "Начать сбор компании на одну встречу (настолки или похожая неформальная тусовка): организатор назвал 1–8 вечеров-вариантов с реальными датами. " +
					"Сам переведи относительные даты («эту пятницу», «на выходных») в YYYY-MM-DD по сегодняшней дате из системного промпта — не передавай их моделью как текст. " +
					"В группе с Ziz создаёт обычный опрос (как create_poll, с несколькими вариантами); want_link=true также даёт короткую ссылку-страницу для тех, кто не в этом чате. Без группы ссылка создаётся всегда (нужен ZIZ_SITES=on). Не зови это снова для той же встречи — используй boardgame_meetup_summary/choose.",
				InputSchema: schema(`{"type":"object","required":["options"],"properties":{
					"notes":{"type":"string","description":"важные условия, например «без алкоголя» — показываются гостям как есть"},
					"want_link":{"type":"boolean","description":"true — дать ссылку даже если есть групповой опрос (часть друзей не в этом чате)"},
					"options":{"type":"array","minItems":1,"maxItems":8,"items":{"type":"object","required":["label","date_iso"],"properties":{
						"label":{"type":"string","description":"как назвать вариант гостю, например «Пятница, 19:00»"},
						"date_iso":{"type":"string","description":"YYYY-MM-DD"},
						"time":{"type":"string","description":"HH:MM, необязательно"}
					}}}
				}}`),
			},
			run: runBoardgameMeetupCreate,
		},
		{
			def: claude.Tool{
				Name:        "boardgame_meetup_summary",
				Description: "Посмотреть текущие ответы на встречу: сколько человек подходит каждый вечер и кто предложил свой дом. meetup_id можно не передавать — возьмётся последняя активная встреча организатора.",
				InputSchema: schema(`{"type":"object","properties":{"meetup_id":{"type":"string"}}}`),
			},
			run: runBoardgameMeetupSummary,
		},
		{
			def: claude.Tool{
				Name:        "boardgame_meetup_choose",
				Description: "Зафиксировать выбранный вечер после того, как организатор решил. option — точная подпись варианта или его id из сводки/создания. Закрывает опрос группы, если он был, и страницу (если была) переводит в режим «итог».",
				InputSchema: schema(`{"type":"object","required":["option"],"properties":{"meetup_id":{"type":"string"},"option":{"type":"string"}}}`),
			},
			run: runBoardgameMeetupChoose,
		},
	}
}

func runBoardgameMeetupCreate(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.boardgames == nil {
		return nil, errNoBoardgames
	}
	var p struct {
		Notes    string              `json:"notes"`
		WantLink bool                `json:"want_link"`
		Options  []boardgames.Option `json:"options"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	created, err := a.boardgames.Create(ctx, tc.handle, tc.group, p.Notes, p.Options, p.WantLink)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"meetup_id": created.Meetup.ID, "options": meetupOptionsOut(created.Meetup)}
	if created.URL != "" {
		out["url"] = created.URL
	}
	if created.Meetup.GroupID != "" {
		out["note"] = "[internal note — do not quote, reply in the user's language] a poll was posted to this group; invite people to vote, don't retell the options as text"
	}
	return out, nil
}

func runBoardgameMeetupSummary(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.boardgames == nil {
		return nil, errNoBoardgames
	}
	var p struct {
		MeetupID string `json:"meetup_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	s, err := a.boardgames.Summary(ctx, tc.handle, strings.TrimSpace(p.MeetupID))
	if err != nil {
		return nil, err
	}
	totals := make([]map[string]any, 0, len(s.Totals))
	for _, t := range s.Totals {
		totals = append(totals, map[string]any{"option_id": t.Option.ID, "label": t.Option.Label, "total": t.Total(), "page_names": t.PageNames})
	}
	offers := make([]map[string]any, 0, len(s.HostOffers))
	for _, o := range s.HostOffers {
		offers = append(offers, map[string]any{"name": o.Name, "note": o.Note})
	}
	return map[string]any{"totals": totals, "respondents": s.Respondents, "host_offers": offers}, nil
}

func runBoardgameMeetupChoose(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.boardgames == nil {
		return nil, errNoBoardgames
	}
	var p struct {
		MeetupID string `json:"meetup_id"`
		Option   string `json:"option"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Option) == "" {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] option is required")
	}
	m, err := a.boardgames.Choose(ctx, tc.handle, tc.group, strings.TrimSpace(p.MeetupID), strings.TrimSpace(p.Option))
	if err != nil {
		return nil, err
	}
	chosen, _ := m.Chosen()
	return map[string]any{"meetup_id": m.ID, "chosen": chosen.Label, "date_iso": chosen.DateISO, "time": chosen.Time,
		"note": "[internal note — do not quote, reply in the user's language] tell the organizer this is now settled; if a venue is needed next, find_places + request_quotes are the normal next step"}, nil
}

func meetupOptionsOut(m boardgames.Meetup) []map[string]any {
	out := make([]map[string]any, 0, len(m.Options))
	for _, o := range m.Options {
		out = append(out, map[string]any{"id": o.ID, "label": o.Label})
	}
	return out
}
