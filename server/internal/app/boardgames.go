package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/sites/templates"
)

// boardgameManager implements agent.BoardgameActions (задача 50): it owns
// no votes itself — it composes a.groups' native poll and a.sites' link
// page (Kind "meetup") behind the plain boardgames.Store record, and merges
// whichever of the two a given meetup actually used (boardgames.Merge) into
// one Summary. groups is nil when ZIZ_GROUPS=off; a.sites is nil when
// ZIZ_SITES=off — either missing simply narrows which delivery channel a
// meetup can use, same as every other optional feature in this codebase.
type boardgameManager struct {
	a      *app
	store  *boardgames.Store
	groups *groupManager
}

func newBoardgameManager(a *app, store *boardgames.Store, groups *groupManager) *boardgameManager {
	return &boardgameManager{a: a, store: store, groups: groups}
}

func (b *boardgameManager) Create(ctx context.Context, owner string, msg *group.Message, notes string, options []boardgames.Option, wantLink bool) (agent.BoardgameCreated, error) {
	m, err := b.store.Create(owner, notes, options, b.a.cfg.Location, time.Now())
	if err != nil {
		return agent.BoardgameCreated{}, err
	}
	if msg != nil && b.groups != nil {
		labels := make([]string, len(m.Options))
		for i, o := range m.Options {
			labels[i] = o.Label
		}
		poll, err := b.groups.CreatePoll(ctx, *msg, "Когда собираемся на настолки?", labels, true)
		if err != nil {
			return agent.BoardgameCreated{}, fmt.Errorf("создать опрос в группе: %w", err)
		}
		if m, err = b.store.AttachPoll(owner, m.ID, msg.GroupID, poll.ID); err != nil {
			return agent.BoardgameCreated{}, err
		}
	}
	var url string
	if msg == nil || wantLink {
		if b.a.sites == nil {
			if msg == nil {
				return agent.BoardgameCreated{}, errors.New("нужна ссылка на страницу встречи, но мини-сайты выключены (ZIZ_SITES=off); доступен только опрос внутри группового чата")
			}
			// Asked for a link on top of the group poll, but there is nowhere
			// to host one: the poll alone still works, so don't fail the call.
		} else {
			siteResult, err := b.createMeetupPage(owner, m, notes)
			if err != nil {
				return agent.BoardgameCreated{}, fmt.Errorf("создать страницу встречи: %w", err)
			}
			if m, err = b.store.AttachSite(owner, m.ID, siteResult.slug); err != nil {
				return agent.BoardgameCreated{}, err
			}
			url = siteResult.url
		}
	}
	return agent.BoardgameCreated{Meetup: m, URL: url}, nil
}

type meetupSiteResult struct{ slug, url string }

func (b *boardgameManager) createMeetupPage(owner string, m boardgames.Meetup, notes string) (meetupSiteResult, error) {
	program := make([]templates.ProgramItem, len(m.Options))
	for i, o := range m.Options {
		program[i] = templates.ProgramItem{ID: o.ID, Time: o.Time, Title: o.Label}
	}
	content := templates.SiteContent{Kind: templates.Meetup, Title: "Настольные игры", RSVP: true, Program: program}
	if notes != "" {
		content.Notes = []templates.Note{{Title: "Важно", Text: notes}}
	}
	result, err := b.a.sites.CreateDirect(owner, content)
	if err != nil {
		return meetupSiteResult{}, err
	}
	if _, err := b.a.sites.SetExpiry(owner, result.Site.Slug, m.ExpiresAt); err != nil {
		return meetupSiteResult{}, err
	}
	return meetupSiteResult{slug: result.Site.Slug, url: result.URL}, nil
}

func (b *boardgameManager) Summary(ctx context.Context, owner, meetupID string) (boardgames.Summary, error) {
	m, err := b.resolveMeetup(owner, meetupID)
	if err != nil {
		return boardgames.Summary{}, err
	}
	var pollVotes []int
	var pollVoters int
	if m.PollID != "" {
		if res, err := b.a.groups.Result(m.PollID); err == nil {
			pollVotes, pollVoters = res.Votes, res.Voters
		}
	}
	var guests []boardgames.GuestAnswer
	if m.SiteSlug != "" && b.a.sites != nil {
		if rsvps, err := b.a.sites.RSVPs(owner, m.SiteSlug); err == nil {
			for _, r := range rsvps {
				guests = append(guests, boardgames.GuestAnswer{Name: r.Name, OptionIDs: r.Options, CanHost: r.CanHost, HostNote: r.HostNote})
			}
		}
	}
	return boardgames.Merge(m, pollVotes, pollVoters, guests), nil
}

func (b *boardgameManager) Choose(ctx context.Context, owner string, msg *group.Message, meetupID, option string) (boardgames.Meetup, error) {
	m, err := b.resolveMeetup(owner, meetupID)
	if err != nil {
		return boardgames.Meetup{}, err
	}
	optionID, err := resolveMeetupOption(m, option)
	if err != nil {
		return boardgames.Meetup{}, err
	}
	m, err = b.store.Choose(owner, m.ID, optionID)
	if err != nil {
		return boardgames.Meetup{}, err
	}
	chosen, _ := m.Chosen()
	if m.PollID != "" && msg != nil && msg.GroupID == m.GroupID && b.groups != nil {
		if _, err := b.groups.ClosePoll(ctx, *msg, m.PollID); err != nil {
			b.a.log.Warn("boardgames: close poll", "meetup", m.ID, "err", err)
		}
	}
	if m.SiteSlug != "" && b.a.sites != nil {
		b.closeMeetupPage(owner, m.SiteSlug, chosen)
	}
	return m, nil
}

func (b *boardgameManager) closeMeetupPage(owner, slug string, chosen boardgames.Option) {
	site, err := b.a.sites.Get(owner, slug)
	if err != nil {
		b.a.log.Warn("boardgames: load site for outcome note", "slug", slug, "err", err)
		return
	}
	content := site.Content
	content.RSVP = false
	content.Notes = append(content.Notes, templates.Note{Title: "Итог", Text: "Выбрано: " + chosen.Label + ". Спасибо всем, кто ответил!"})
	if _, err := b.a.sites.UpdateDirect(owner, slug, content); err != nil {
		b.a.log.Warn("boardgames: close meetup page", "slug", slug, "err", err)
	}
}

func (b *boardgameManager) resolveMeetup(owner, meetupID string) (boardgames.Meetup, error) {
	if meetupID != "" {
		return b.store.Get(owner, meetupID)
	}
	if m, ok := b.store.ActiveForOwner(owner); ok {
		return m, nil
	}
	return boardgames.Meetup{}, errors.New("нет активной встречи; сначала собери варианты через boardgame_meetup_create")
}

// resolveMeetupOption accepts an option's id, its exact label (case folded)
// or a 1-based position ("второй вариант" → "2") — organizers naming the
// pick in plain words is the common case, not the id the tool returned.
func resolveMeetupOption(m boardgames.Meetup, option string) (string, error) {
	option = strings.TrimSpace(option)
	for _, o := range m.Options {
		if o.ID == option {
			return o.ID, nil
		}
	}
	for _, o := range m.Options {
		if strings.EqualFold(o.Label, option) {
			return o.ID, nil
		}
	}
	if n, err := strconv.Atoi(option); err == nil && n >= 1 && n <= len(m.Options) {
		return m.Options[n-1].ID, nil
	}
	return "", fmt.Errorf("неизвестный вариант вечера %q", option)
}
