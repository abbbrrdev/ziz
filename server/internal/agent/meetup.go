package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

// MeetupActions is implemented by app; msg is the trusted originating group
// message, never a model-supplied group or organizer identity.
type MeetupActions interface {
	Create(context.Context, group.Message, MeetupCreateRequest) (MeetupResult, error)
	Cancel(context.Context, group.Message, string) (MeetupResult, error)
	Reschedule(context.Context, group.Message, string, []string) (MeetupResult, error)
	FindPlaces(context.Context, group.Message, string) ([]MeetupPlace, error)
	ChoosePlace(context.Context, group.Message, string, string) (MeetupResult, error)
	ProposeBooking(context.Context, group.Message, string, MeetupBookingRequest) error
}

type MeetupBookingRequest struct {
	Kind            string `json:"kind"`
	DurationMinutes int    `json:"duration_minutes"`
	Name            string `json:"name"`
}

type MeetupCreateRequest struct {
	Activity string   `json:"activity"`
	District string   `json:"district"`
	Budget   *int64   `json:"budget"`
	Slots    []string `json:"slots"`
}
type MeetupResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}
type MeetupPlace struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

func (a *Agent) SetMeetupActions(actions MeetupActions) {
	a.meetup = actions
	if actions == nil {
		return
	}
	if _, ok := a.toolIndex["meetup_create"]; ok {
		return
	}
	for _, t := range meetupTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
}

var errMeetupUnavailable = errors.New("[internal note — do not quote, reply in the user's language] meetups are unavailable for this group member")
var meetupDating = regexp.MustCompile(`(?i)(знакомств|найди\s+(мне\s+)?(девуш|парн|женщин|мужчин)|свидани|dating|matchmak|серік\s+тап|танысу)`)
var meetupCollectMoney = regexp.MustCompile(`(?i)(собери\s+(мне\s+)?деньги|собрать\s+деньги|собирай\s+деньги|прими\s+оплату|collect\s+(the\s+)?money|accept\s+payment)`)

func meetupAllowed(a *Agent, tc toolCtx) bool {
	return a.meetup != nil && tc.group != nil && tc.group.GroupID != "" && tc.group.Author.ID != "" && !tc.automation && (a.skillGate == nil || a.skillGate(tc.group.Author.ID, "meetup"))
}
func decodeMeetup(in json.RawMessage, dst any) error {
	d := json.NewDecoder(bytes.NewReader(in))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("invalid meetup input")
	}
	return nil
}
func meetupSlots(slots []string, now time.Time) bool {
	if len(slots) < 2 || len(slots) > 4 || now.IsZero() {
		return false
	}
	seen := make(map[int64]bool, len(slots))
	for _, s := range slots {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil || !t.After(now.Add(24*time.Hour)) || seen[t.Unix()] {
			return false
		}
		seen[t.Unix()] = true
	}
	return true
}
func meetupTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "meetup_create", Description: "Start a group activity meetup and group time poll only when activity, district, per-person budget, and 2–4 specific future time slots are known. Missing information must be asked together in one message. Organizer is the person who asked; never specify them as an argument. No dating or collecting payments.", InputSchema: schema(`{"type":"object","additionalProperties":false,"required":["activity","district","budget","slots"],"properties":{"activity":{"type":"string"},"district":{"type":"string"},"budget":{"type":"integer","minimum":0,"description":"tenge per person, 0 if free"},"slots":{"type":"array","minItems":2,"maxItems":4,"items":{"type":"string","description":"RFC3339 date and time"}}}}`)}, run: runMeetupCreate},
		{def: claude.Tool{Name: "meetup_cancel", Description: "Cancel a group meetup at the organizer's request; server checks organizer.", InputSchema: meetupIDSchema()}, run: runMeetupCancel},
		{def: claude.Tool{Name: "meetup_reschedule", Description: "Reschedule a meetup at the organizer's request; provide 2–4 exact new time slots. Server checks organizer.", InputSchema: schema(`{"type":"object","additionalProperties":false,"required":["meetup_id","slots"],"properties":{"meetup_id":{"type":"string"},"slots":{"type":"array","minItems":2,"maxItems":4,"items":{"type":"string"}}}}`)}, run: runMeetupReschedule},
		{def: claude.Tool{Name: "meetup_find_places", Description: "Find suitable places for a meetup after voting closes; server uses trusted activity and district.", InputSchema: meetupIDSchema()}, run: runMeetupFindPlaces},
		{def: claude.Tool{Name: "meetup_choose_place", Description: "Select a previously offered place by ID; only the organizer can choose.", InputSchema: schema(`{"type":"object","additionalProperties":false,"required":["meetup_id","place_id"],"properties":{"meetup_id":{"type":"string"},"place_id":{"type":"string"}}}`)}, run: runMeetupChoosePlace},
		{def: claude.Tool{Name: "meetup_propose_booking", Description: "Ask for booking confirmation. For a live call obtain the organizer’s booking name, venue kind (court, field, hall) and duration in minutes; never invent them. Never call without an explicit yes on the card.", InputSchema: schema(`{"type":"object","additionalProperties":false,"required":["meetup_id"],"properties":{"meetup_id":{"type":"string"},"kind":{"type":"string","enum":["court","field","hall"]},"duration_minutes":{"type":"integer"},"name":{"type":"string"}}}`)}, run: runMeetupProposeBooking},
	}
}
func meetupIDSchema() json.RawMessage {
	return schema(`{"type":"object","additionalProperties":false,"required":["meetup_id"],"properties":{"meetup_id":{"type":"string"}}}`)
}
func runMeetupCreate(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !meetupAllowed(a, tc) {
		return nil, errMeetupUnavailable
	}
	var r MeetupCreateRequest
	if err := decodeMeetup(in, &r); err != nil {
		return nil, err
	}
	r.Activity, r.District = strings.TrimSpace(r.Activity), strings.TrimSpace(r.District)
	if meetupDating.MatchString(tc.userText+" "+r.Activity) || meetupCollectMoney.MatchString(tc.userText+" "+r.Activity) {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] matchmaking and collecting payments are unavailable")
	}
	if r.Activity == "" || len([]rune(r.Activity)) > 100 || r.District == "" || len([]rune(r.District)) > 100 || r.Budget == nil || *r.Budget < 0 || !meetupSlots(r.Slots, tc.now) {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] ask once for the activity, district, per-person budget and 2–4 future time slots; do not invent missing details")
	}
	return a.meetup.Create(ctx, *tc.group, r)
}

type meetupIDArgs struct {
	MeetupID string `json:"meetup_id"`
}

func meetupID(in json.RawMessage) (string, error) {
	var p meetupIDArgs
	if err := decodeMeetup(in, &p); err != nil {
		return "", err
	}
	p.MeetupID = strings.TrimSpace(p.MeetupID)
	if p.MeetupID == "" || len(p.MeetupID) > 128 {
		return "", errors.New("invalid meetup id")
	}
	return p.MeetupID, nil
}
func runMeetupCancel(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !meetupAllowed(a, tc) {
		return nil, errMeetupUnavailable
	}
	id, err := meetupID(in)
	if err != nil {
		return nil, err
	}
	return a.meetup.Cancel(ctx, *tc.group, id)
}
func runMeetupReschedule(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !meetupAllowed(a, tc) {
		return nil, errMeetupUnavailable
	}
	var p struct {
		MeetupID string   `json:"meetup_id"`
		Slots    []string `json:"slots"`
	}
	if err := decodeMeetup(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.MeetupID) == "" || len(p.MeetupID) > 128 || !meetupSlots(p.Slots, tc.now) {
		return nil, errors.New("invalid meetup or time slots")
	}
	return a.meetup.Reschedule(ctx, *tc.group, p.MeetupID, p.Slots)
}
func runMeetupFindPlaces(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !meetupAllowed(a, tc) {
		return nil, errMeetupUnavailable
	}
	id, err := meetupID(in)
	if err != nil {
		return nil, err
	}
	return a.meetup.FindPlaces(ctx, *tc.group, id)
}
func runMeetupChoosePlace(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !meetupAllowed(a, tc) {
		return nil, errMeetupUnavailable
	}
	var p struct {
		MeetupID string `json:"meetup_id"`
		PlaceID  string `json:"place_id"`
	}
	if err := decodeMeetup(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.MeetupID) == "" || len(p.MeetupID) > 128 || strings.TrimSpace(p.PlaceID) == "" || len(p.PlaceID) > 128 {
		return nil, errors.New("invalid meetup or place id")
	}
	return a.meetup.ChoosePlace(ctx, *tc.group, p.MeetupID, p.PlaceID)
}
func runMeetupProposeBooking(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if !meetupAllowed(a, tc) {
		return nil, errMeetupUnavailable
	}
	var p struct {
		MeetupID string `json:"meetup_id"`
		MeetupBookingRequest
	}
	if err := decodeMeetup(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.MeetupID) == "" || len(p.MeetupID) > 128 {
		return nil, errors.New("invalid meetup id")
	}
	if err := a.meetup.ProposeBooking(ctx, *tc.group, p.MeetupID, p.MeetupBookingRequest); err != nil {
		return nil, err
	}
	return map[string]string{"status": "[internal note — do not quote, reply in the user's language] booking choice or confirmation shown, wait for organizer"}, nil
}

func withoutMeetupTools(defs []claude.Tool) []claude.Tool {
	out := make([]claude.Tool, 0, len(defs))
	for _, def := range defs {
		if !strings.HasPrefix(def.Name, "meetup_") {
			out = append(out, def)
		}
	}
	return out
}
