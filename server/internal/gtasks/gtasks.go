// Package gtasks talks to the Google Tasks API on behalf of one connected
// Google account at a time (see internal/google for the OAuth side): listing
// open tasks on the default list, adding a new one and marking one done.
package gtasks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// Task is a single item on the person's default Google Tasks list.
type Task struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Notes     string     `json:"notes,omitempty"`
	Due       *time.Time `json:"due,omitempty"`
	Completed bool       `json:"completed"`
}

type Client struct {
	HTTP    *http.Client
	BaseURL string // https://tasks.googleapis.com/tasks/v1/lists/@default
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}, BaseURL: "https://tasks.googleapis.com/tasks/v1/lists/@default"}
}

// List returns up to limit open (not yet completed) tasks, due date first
// among those that have one.
func (c *Client) List(ctx context.Context, token string, limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 20
	}
	u := fmt.Sprintf("%s/tasks?showCompleted=false&showHidden=false&maxResults=%d", c.BaseURL, limit)
	var raw struct {
		Items []gTask `json:"items"`
	}
	if err := c.get(ctx, token, u, &raw); err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(raw.Items))
	for _, g := range raw.Items {
		out = append(out, g.toTask())
	}
	return out, nil
}

// Add creates a new task on the default list. due may be nil for a task
// without a deadline.
func (c *Client) Add(ctx context.Context, token, title, notes string, due *time.Time) (Task, error) {
	body := map[string]any{"title": title}
	if notes != "" {
		body["notes"] = notes
	}
	if due != nil {
		body["due"] = dueTime(*due).Format(time.RFC3339)
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Task{}, err
	}
	var g gTask
	if err := c.do(ctx, token, http.MethodPost, c.BaseURL+"/tasks", b, &g); err != nil {
		return Task{}, err
	}
	return g.toTask(), nil
}

// Complete marks a task done by id.
func (c *Client) Complete(ctx context.Context, token, id string) (Task, error) {
	b, _ := json.Marshal(map[string]string{"status": "completed"})
	var g gTask
	if err := c.do(ctx, token, http.MethodPatch, c.BaseURL+"/tasks/"+id, b, &g); err != nil {
		return Task{}, err
	}
	return g.toTask(), nil
}

// dueTime zeroes the time-of-day: Google Tasks only stores a date, ignoring
// whatever time component is sent.
func dueTime(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

type gTask struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Notes     string `json:"notes"`
	Due       string `json:"due"`
	Status    string `json:"status"`
	Completed string `json:"completed"`
}

func (g gTask) toTask() Task {
	t := Task{ID: g.ID, Title: g.Title, Notes: g.Notes, Completed: g.Status == "completed"}
	if g.Due != "" {
		if due, err := time.Parse(time.RFC3339, g.Due); err == nil {
			t.Due = &due
		}
	}
	return t
}

func (c *Client) get(ctx context.Context, token, u string, out any) error {
	return c.do(ctx, token, http.MethodGet, u, nil, out)
}

func (c *Client) do(ctx context.Context, token, method, u string, body []byte, out any) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return redact.Secret(err, token)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return redact.Secret(err, token)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("tasks %s %s: status %d: %s", method, u, resp.StatusCode, trimBody(respBody))
	}
	if out == nil || len(respBody) == 0 {
		return nil
	}
	return json.Unmarshal(respBody, out)
}

func trimBody(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "…"
	}
	return string(b)
}
