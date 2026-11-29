package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/meetup"
	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/twogis"
)

func (m *meetupManager) FindPlaces(ctx context.Context, msg group.Message, id string) ([]agent.MeetupPlace, error) {
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	return m.findPlaces(ctx, msg, id)
}

func (m *meetupManager) findPlaces(ctx context.Context, msg group.Message, id string) ([]agent.MeetupPlace, error) {
	meeting, ok := m.store.Get(msg.GroupID, id)
	if !ok {
		return nil, meetup.ErrNotFound
	}
	if meeting.Organizer != msg.Author.ID {
		return nil, meetup.ErrOrganizer
	}
	if !meeting.Closed || meeting.Cancelled || meeting.ChosenSlot == "" {
		return nil, meetup.ErrClosed
	}
	city, ok := kino.CityByID(m.a.cfg.DefaultCity)
	if !ok {
		return nil, errors.New("city not configured")
	}
	finder := m.finder
	if finder == nil {
		finder = osmFinder(m.a.cfg)
		if m.a.cfg.TwoGISKey != "" {
			finder = twogis.New(m.a.cfg.TwoGISKey)
		}
	}
	found, err := finder.Search(ctx, meeting.Activity+" "+meeting.District, city.Lat, city.Lon, 25000, 3, m.a.now())
	if err != nil {
		return nil, err
	}
	if len(found) < 2 {
		return nil, errors.New("fewer than two suitable places found")
	}
	if len(found) > 3 {
		found = found[:3]
	}
	venues := make([]meetup.Venue, 0, len(found))
	for _, p := range found {
		if strings.TrimSpace(p.Name) == "" {
			continue
		}
		var b [12]byte
		if _, err = rand.Read(b[:]); err != nil {
			return nil, err
		}
		phone := ""
		for _, v := range p.Phones {
			if phone = places.Phone(v); phone != "" {
				break
			}
		}
		venues = append(venues, meetup.Venue{ID: hex.EncodeToString(b[:]), Name: p.Name, Address: p.Address, Phone: phone, URL: p.URL, Source: finder.Source()})
	}
	if len(venues) < 2 {
		return nil, errors.New("fewer than two suitable places found")
	}
	if err = m.store.SetVenues(msg.GroupID, id, msg.Author.ID, venues); err != nil {
		return nil, err
	}
	if m.a.confirm == nil || m.a.confirm.rich == nil {
		return nil, errors.New("selection cards unavailable")
	}
	options := rich.Options{Title: i18n.T(m.lang(msg.GroupID, msg.Author.ID), "meetup.choose_place")}
	result := make([]agent.MeetupPlace, 0, len(venues))
	for _, v := range venues {
		options.Items = append(options.Items, rich.Option{Title: v.Name, Subtitle: v.Address, Choice: "meetup:" + id + ":" + v.ID})
		result = append(result, agent.MeetupPlace{ID: v.ID, Name: v.Name, Address: v.Address})
	}
	if _, err = m.a.confirm.rich.showOptions(ctx, msg.GroupID, &msg, options, "button_meetup"); err != nil {
		return nil, err
	}
	return result, nil
}

// Model-supplied IDs are never accepted as a selection. The matching action
// batch binds a real button press to the organizer and the group.
func (m *meetupManager) ChoosePlace(context.Context, group.Message, string, string) (agent.MeetupResult, error) {
	return agent.MeetupResult{}, errors.New("the organizer must select a place using the card")
}

func (m *meetupManager) selectAction(ctx context.Context, act action.Action) (string, bool) {
	if !strings.HasPrefix(act.Payload, "meetup:") {
		return "", false
	}
	if !m.a.cfg.Meetup || !m.a.skillGate(act.Author, "meetup") {
		return "[meetup disabled]", true
	}
	parts := strings.Split(act.Payload, ":")
	if len(parts) != 3 || act.Group == "" || act.Author == "" || act.Owner != act.Group {
		return "[meetup selection invalid]", true
	}
	m.calendarMu.Lock()
	defer m.calendarMu.Unlock()
	_, err := m.store.SelectVenue(act.Group, parts[1], act.Author, parts[2])
	if err != nil {
		return "[meetup selection no longer valid]", true
	}
	m.cancelCall(parts[1])
	if err := m.startAttendancePoll(ctx, act.Group, parts[1], act.Author); err != nil {
		return "[internal note — place selected but attendance poll could not be created; tell the organizer]", true
	}
	return "[internal note — place selected and attendance poll sent; ask whether the organizer wants booking details]", true
}
