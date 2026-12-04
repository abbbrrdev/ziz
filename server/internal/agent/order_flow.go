package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/orderflow"
)

// OrderFlow is implemented by internal/app: it keeps an order Ziz finishes
// by itself (branch choice → one confirmation card → WhatsApp chat with the
// venue → result back in the same chat). See internal/orderflow.
type OrderFlow interface {
	// BeginOrder stores the order and shows the branch list in its chat.
	BeginOrder(ctx context.Context, grp *group.Message, o orderflow.Order) error
	// OrderStatus is the ready status line(s) for the chat's orders; "" when none.
	OrderStatus(chat string) string
}

func (a *Agent) SetOrderFlow(f OrderFlow) { a.orderFlow = f }

func orderFlowTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "order_branches",
				Description: "Довести заказ/бронь в заведении-сети до конца самому, когда через сайт нельзя: нужен вход, CAPTCHA, оплата, " +
					"или онлайн-заказа нет. НЕ отправляй человека оформлять самому и не давай ему номер «позвоните сами». Сервер найдёт " +
					"в справочнике все точки сети в городе (адрес, часы, телефон), покажет их в этом же чате и спросит, с какой забирать; " +
					"дальше — проверка часов, карточка подтверждения и сообщение заведению в WhatsApp. Передай все известные детали заказа.",
				InputSchema: schema(`{"type":"object","required":["business"],"properties":{
					"business":{"type":"string","description":"название сети как его написал человек: «Тәп-Тәтті»"},
					"aliases":{"type":"array","items":{"type":"string"},"maxItems":4,"description":"другие написания: «TapTatti», «Тап-Татти»"},
					"city":{"type":"string","description":"город; по умолчанию город чата"},
					"item":{"type":"string","description":"что заказать: «торт «Трилече»»"},
					"quantity":{"type":"string"},"date":{"type":"string","description":"YYYY-MM-DD"},"time":{"type":"string","description":"HH:MM"},
					"fulfillment":{"type":"string","description":"самовывоз или доставка"},"name":{"type":"string","description":"на чьё имя"},
					"notes":{"type":"string","description":"надпись, начинка и прочие пожелания"}}}`),
			},
			run: runOrderBranches,
		},
		{
			def: claude.Tool{
				Name: "order_status",
				Description: "Что с заказом, который Ziz ведёт с заведением в этом чате (ждём ответа, вопрос заведения, предоплата, подтверждено). " +
					"Зови на «что там с тортом/заказом?», ответ перескажи коротко своими словами.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.orderFlow == nil {
					return map[string]any{"orders": "нет активных заказов"}, nil
				}
				s := a.orderFlow.OrderStatus(tc.handle)
				if s == "" {
					s = "нет активных заказов в этом чате"
				}
				return map[string]any{"status": s}, nil
			},
		},
	}
}

func runOrderBranches(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Business, City, Item, Quantity, Date, Time, Fulfillment, Name, Notes string
		Aliases                                                              []string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Business) == "" {
		return nil, errors.New("business is empty")
	}
	if a.orderFlow == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] direct ordering isn't available here (no WhatsApp channel); offer to call the venue or give its number")
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	author, authorName := tc.handle, ""
	if tc.group != nil {
		author, authorName = tc.author.ID, tc.author.Name
	}
	o := orderflow.Order{Chat: tc.handle, Author: author, AuthorName: authorName, Business: strings.TrimSpace(p.Business), Aliases: p.Aliases,
		City: city.Name, Item: p.Item, Quantity: p.Quantity, Date: p.Date, Time: p.Time, Fulfillment: p.Fulfillment, Name: p.Name, Notes: p.Notes}
	branches, err := a.chainBranches(ctx, city, o.Business, o.Aliases)
	if err != nil {
		return nil, err
	}
	if len(branches) == 0 {
		return map[string]any{"found": 0, "note": "[internal note — do not quote, reply in the user's language] no branches of this chain in the places directory. Find the venue's phone with search__web_search if available and then use contact_business; otherwise ask the person for the address or number. Don't send the person to order themselves."}, nil
	}
	o.Branches = branches
	if tc.group != nil {
		o.Channel, o.GroupTitle = tc.group.Channel, tc.group.GroupTitle
	}
	if err := a.orderFlow.BeginOrder(ctx, tc.group, o); err != nil {
		return nil, err
	}
	claude.TurnFrom(ctx).MarkCardFinal(orderflow.BranchesText(o.Business, o.City, branches))
	return map[string]any{"found": len(branches), "shown": true,
		"note": "[internal note — do not quote] the branch list with the question «с какой забираете?» is already in the chat and is the whole reply. Reply with an empty message — any text you write now is not sent."}, nil
}

// ChainBranches is order_branches' search for internal/app (a blocked site
// order): every branch of business in the chat's city.
func (a *Agent) ChainBranches(ctx context.Context, chat, business string, aliases []string) ([]orderflow.Branch, string, error) {
	u := a.store.User(chat, 0)
	city, ok := kino.CityByID(u.City)
	if !ok {
		city, _ = kino.CityByID(a.defaultCity)
	}
	b, err := a.chainBranches(ctx, city, business, aliases)
	return b, city.Name, err
}

// maxBranches caps one chain's list (the chat shows orderflow.ListMax at a time).
const maxBranches = 12

func (a *Agent) chainBranches(ctx context.Context, city kino.City, business string, aliases []string) ([]orderflow.Branch, error) {
	if a.places == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] place search is not configured; use search__web_search if available")
	}
	names := append([]string{business}, aliases...)
	var all []orderflow.Branch
	var sites []string
	seen := map[string]bool{}
	var lastErr error
	for i, q := range names {
		if i >= 3 || strings.TrimSpace(q) == "" {
			break
		}
		found, err := a.places.Search(ctx, q, city.Lat, city.Lon, 30_000, maxBranches, a.now().In(a.loc))
		if err != nil {
			lastErr = err
			continue
		}
		for _, p := range found {
			if p.Website != "" && orderflow.SameChain(p.Name, names...) && !slices.Contains(sites, p.Website) {
				sites = append(sites, p.Website)
			}
		}
		for _, b := range orderflow.Branches(found, names...) {
			// the same point found by two spellings; a street-only address
			// alone doesn't make two far-apart branches one
			key := orderflow.ChainKey(cmp.Or(b.Address, b.Name+b.Phone)) + fmt.Sprintf("@%.3f,%.3f", b.Lat, b.Lon)
			if !seen[key] {
				seen[key] = true
				all = append(all, b)
			}
		}
	}
	if len(all) == 0 && lastErr != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] place search failed; use search__web_search if available: %w", lastErr)
	}
	if len(all) > maxBranches {
		all = all[:maxBranches]
	}
	return a.fillBranchAddresses(ctx, city, business, names, all, sites), nil
}
