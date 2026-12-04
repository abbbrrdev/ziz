package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/store"
)

// branchList is the current page of the order's branch list.
func branchList(o orderflow.Order) orderflow.List {
	shown, more := orderflow.Page(o.Branches, o.District, o.Page)
	return orderflow.List{Business: o.Business, City: o.City, District: o.District, Branches: o.Branches,
		Shown: shown, More: more, Private: !o.InGroup()}
}

// showBranches posts the branch list once: a card with at most
// orderflow.ListMax branches (+ «Ещё N»), or the numbered text where
// cards don't work. No second «выберите…» message follows.
func (f *orderFlowManager) showBranches(ctx context.Context, o orderflow.Order, grp *group.Message) error {
	if grp == nil {
		grp = orderFlowCtx{o}.groupMessage()
	}
	l := branchList(o)
	text := l.Text()
	if len(o.Branches) == 1 {
		f.say(ctx, o.Chat, text)
		return f.pickBranch(ctx, o, 0)
	}
	items := make([]rich.Option, 0, len(l.Shown)+1)
	for _, i := range l.Shown {
		b := o.Branches[i]
		items = append(items, rich.Option{Title: trimRunes(b.Label(), 110), Subtitle: trimRunes(b.Details(), 300), Choice: fmt.Sprintf("order_branch:%s:%d", o.ID, i)})
	}
	if l.More > 0 {
		items = append(items, rich.Option{Title: fmt.Sprintf("Ещё %d", l.More), Choice: fmt.Sprintf("order_branch:%s:more", o.ID)})
	}
	title := l.Header() + " — с какой забираете?"
	if hint := listHint(l); hint != "" && len([]rune(title+" "+hint)) <= 160 {
		title += " " + hint
	}
	title = trimRunes(title, 160)
	if _, err := f.a.confirm.rich.showOptions(ctx, o.Chat, grp, rich.Options{Title: title, Items: items}, "order_branch"); err != nil && err != rich.ErrAlreadyShown {
		f.say(ctx, o.Chat, text) // no card on this channel — the numbered text still works with «ответьте цифрой»
		return nil
	}
	_ = f.a.store.AppendHistory(o.Chat, store.Turn{Role: "assistant", Text: text, At: f.a.now()})
	return nil
}

// listHint goes into the card title: how to narrow a long list.
func listHint(l orderflow.List) string {
	var parts []string
	if l.More > 0 && l.District == "" && hasDistrict(l.Branches) {
		parts = append(parts, "Напишите район — покажу точки там.")
	}
	if l.Private && !hasDistance(l.Branches) {
		parts = append(parts, "Пришлите локацию — покажу ближайшую.")
	}
	return strings.Join(parts, " ")
}

func hasDistrict(bs []orderflow.Branch) bool {
	for _, b := range bs {
		if b.District != "" {
			return true
		}
	}
	return false
}

func hasDistance(bs []orderflow.Branch) bool {
	for _, b := range bs {
		if b.DistKm > 0 {
			return true
		}
	}
	return false
}

// morePage shows the next page of the branch list («Ещё N» / «ещё»).
func (f *orderFlowManager) morePage(ctx context.Context, o orderflow.Order) error {
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error {
		if _, more := orderflow.Page(o.Branches, o.District, o.Page); more > 0 {
			o.Page++
		} else {
			o.Page, o.District = 0, "" // past the end: start over with every branch
		}
		return nil
	})
	if err != nil {
		return err
	}
	return f.showBranches(ctx, o, nil)
}

// choosingMessage handles the author's words while the branch list is
// open: «ещё» → next page, a district name → that district's branches.
func (f *orderFlowManager) choosingMessage(ctx context.Context, chat, author, text string) bool {
	o, ok := f.store.Choosing(chat, author)
	if !ok || len(o.Branches) <= 1 {
		return false
	}
	low := strings.ToLower(strings.Trim(strings.TrimSpace(text), ".!"))
	switch low {
	case "ещё", "еще", "ещё точки", "еще точки", "покажи ещё", "покажи еще", "дальше", "все", "все точки", "тағы":
		return f.morePage(ctx, o) == nil
	}
	if len([]rune(low)) > 40 {
		return false
	}
	d := orderflow.MatchDistrict(o.Branches, low)
	if d == "" {
		return false
	}
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error { o.District, o.Page = d, 0; return nil })
	if err != nil {
		return false
	}
	return f.showBranches(ctx, o, nil) == nil
}

// locationShared re-sorts the author's open branch list in a private chat
// by distance from the shared point; only distances are kept, never the
// point. false when there is no such list.
func (f *orderFlowManager) locationShared(ctx context.Context, handle string, lat, lon float64) bool {
	o, ok := f.store.Choosing(handle, handle)
	if !ok || len(o.Branches) <= 1 {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	o, err := f.store.Update(o.ID, func(o *orderflow.Order) error {
		o.Branches, o.Page, o.District = orderflow.WithDistances(o.Branches, lat, lon), 0, ""
		return nil
	})
	if err != nil || !hasDistance(o.Branches) {
		return false
	}
	return f.showBranches(ctx, o, nil) == nil
}
