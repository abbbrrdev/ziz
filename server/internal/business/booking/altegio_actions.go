package booking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrUncertain means a mutation may have succeeded and must not be retried
// automatically; the owner must reconcile it with Altegio.
var ErrUncertain = errors.New("booking: Altegio outcome unknown; reconcile before retrying")

func (a *Altegio) request(ctx context.Context, method, path string, body, out any, company bool) error {
	var input io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, input)
	if err != nil {
		return ErrInvalid
	}
	auth := "Bearer " + a.partner
	if company {
		auth += ", User " + a.user
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/vnd.api.v2+json")
	req.Header.Set("Content-Type", "application/json")
	client := *a.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		if method != http.MethodGet {
			return ErrUncertain
		}
		return errors.New("booking: Altegio request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return ErrNotFound
	}
	if resp.StatusCode == 409 || resp.StatusCode == 422 {
		return ErrUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if method != http.MethodGet && resp.StatusCode >= 500 {
			return ErrUncertain
		}
		return fmt.Errorf("booking: Altegio HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&envelope) != nil || !envelope.Success {
		if method != http.MethodGet {
			return ErrUncertain
		}
		return errors.New("booking: invalid Altegio response")
	}
	if out != nil && json.Unmarshal(envelope.Data, out) != nil {
		if method != http.MethodGet {
			return ErrUncertain
		}
		return errors.New("booking: invalid Altegio data")
	}
	return nil
}
func numericID(s string) (int64, bool) {
	n, e := strconv.ParseInt(s, 10, 64)
	return n, e == nil && n > 0
}
func phoneKey(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if r != '+' && r != ' ' && r != '-' && r != '(' && r != ')' {
			return ""
		}
	}
	p := b.String()
	if len(p) < 7 || len(p) > 15 {
		return ""
	}
	return p
}
func (a *Altegio) Book(ctx context.Context, slot Slot, c Client) (Appointment, error) {
	if a.registry == nil {
		return Appointment{}, ErrUnsupported
	}
	service, ok := numericID(slot.ServiceID)
	if !ok {
		return Appointment{}, ErrInvalid
	}
	staff, ok := numericID(slot.StaffID)
	if !ok || slot.Start.IsZero() || c.TelegramID == 0 || phoneKey(c.Phone) == "" || strings.TrimSpace(c.Name) == "" {
		return Appointment{}, ErrInvalid
	}
	body := map[string]any{"phone": c.Phone, "fullname": c.Name, "notify_by_sms": 0, "notify_by_email": 0, "appointments": []any{map[string]any{"id": 1, "services": []int64{service}, "staff_id": staff, "datetime": slot.Start.Format("2006-01-02T15:04:05Z07:00")}}}
	var data []struct {
		ID       int64 `json:"id"`
		RecordID int64 `json:"record_id"`
	}
	if err := a.request(ctx, http.MethodPost, "/book_record/"+a.location, body, &data, false); err != nil {
		return Appointment{}, err
	}
	if len(data) != 1 || data[0].ID != 1 || data[0].RecordID <= 0 {
		return Appointment{}, ErrUncertain
	}
	id := strconv.FormatInt(data[0].RecordID, 10)
	if err := a.registry.put(a.location, id, altegioOwner{TelegramID: c.TelegramID, Phone: phoneKey(c.Phone)}); err != nil {
		return Appointment{}, ErrUncertain
	}
	return Appointment{ID: id, Slot: slot, Client: c}, nil
}

type altegioRecord struct {
	ID       int64  `json:"id"`
	StaffID  int64  `json:"staff_id"`
	DateTime string `json:"datetime"`
	Deleted  bool   `json:"deleted"`
	Client   struct {
		Phone string `json:"phone"`
	} `json:"client"`
	Services []struct {
		ID int64 `json:"id"`
	} `json:"services"`
}

func (a *Altegio) ownedRecord(ctx context.Context, id string, c Client) (altegioRecord, error) {
	if a.registry == nil {
		return altegioRecord{}, ErrUnsupported
	}
	if _, ok := numericID(id); !ok {
		return altegioRecord{}, ErrInvalid
	}
	owner, ok := a.registry.owned(a.location, id, c.TelegramID)
	if !ok {
		return altegioRecord{}, ErrForbidden
	}
	var rec altegioRecord
	if err := a.request(ctx, http.MethodGet, "/locations/"+a.location+"/appointments/"+id, nil, &rec, true); err != nil {
		return rec, err
	}
	rid, _ := numericID(id)
	if rec.ID != rid || rec.Deleted {
		return rec, ErrNotFound
	}
	if phoneKey(rec.Client.Phone) == "" || phoneKey(rec.Client.Phone) != owner.Phone {
		return rec, ErrForbidden
	}
	return rec, nil
}
func (a *Altegio) Reschedule(ctx context.Context, id string, c Client, slot Slot) (Appointment, error) {
	rec, err := a.ownedRecord(ctx, id, c)
	if err != nil {
		return Appointment{}, err
	}
	staff, ok := numericID(slot.StaffID)
	if !ok || staff != rec.StaffID || slot.Start.IsZero() || len(rec.Services) != 1 || slot.ServiceID != strconv.FormatInt(rec.Services[0].ID, 10) {
		return Appointment{}, ErrInvalid
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := a.request(ctx, http.MethodPut, "/book_record/"+a.location+"/"+id, map[string]string{"datetime": slot.Start.Format("2006-01-02T15:04:05Z07:00")}, &out, true); err != nil {
		return Appointment{}, err
	}
	rid, _ := numericID(id)
	if out.ID != rid {
		return Appointment{}, ErrUncertain
	}
	return Appointment{ID: id, Slot: slot, Client: c}, nil
}
func (a *Altegio) Cancel(ctx context.Context, id string, c Client) error {
	if _, err := a.ownedRecord(ctx, id, c); err != nil {
		return err
	}
	return a.request(ctx, http.MethodDelete, "/locations/"+a.location+"/appointments/"+id, nil, nil, true)
}
func (a *Altegio) FindClientBookings(ctx context.Context, c Client) ([]Appointment, error) {
	if a.registry == nil {
		return nil, ErrUnsupported
	}
	if c.TelegramID == 0 {
		return nil, ErrInvalid
	}
	var out []Appointment
	for id := range a.registry.list(a.location, c.TelegramID) {
		rec, err := a.ownedRecord(ctx, id, c)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(rec.Services) != 1 {
			return nil, errors.New("booking: unsupported Altegio appointment")
		}
		start, err := parseAltegioTime(rec.DateTime)
		if err != nil {
			return nil, err
		}
		out = append(out, Appointment{ID: id, Client: c, Slot: Slot{ServiceID: strconv.FormatInt(rec.Services[0].ID, 10), StaffID: strconv.FormatInt(rec.StaffID, 10), Start: start}})
	}
	return out, nil
}

func parseAltegioTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, errors.New("booking: invalid Altegio appointment time")
	}
	return t, nil
}
