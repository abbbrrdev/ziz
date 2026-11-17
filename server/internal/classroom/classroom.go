// Package classroom talks to the Google Classroom API on behalf of one
// connected Google account at a time (see internal/google for the OAuth
// side), read-only: active courses and their coursework/deadlines. Ziz never
// submits work, grades, or touches rosters — only classroom.courses.readonly
// and classroom.coursework.me.readonly are requested.
package classroom

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// Course is an active Classroom course the connected person is enrolled in.
type Course struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Assignment is one piece of coursework, with its due date resolved to the
// person's local time zone (nil if the teacher set no deadline).
type Assignment struct {
	ID         string     `json:"id"`
	CourseID   string     `json:"course_id"`
	CourseName string     `json:"course_name"`
	Title      string     `json:"title"`
	DueAt      *time.Time `json:"due_at,omitempty"`
	Link       string     `json:"link,omitempty"`
}

type Client struct {
	HTTP    *http.Client
	BaseURL string // https://classroom.googleapis.com/v1
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}, BaseURL: "https://classroom.googleapis.com/v1"}
}

// ListCourses returns the person's active courses.
func (c *Client) ListCourses(ctx context.Context, token string) ([]Course, error) {
	var out []Course
	pageToken := ""
	for {
		q := url.Values{"studentId": {"me"}, "courseStates": {"ACTIVE"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var raw struct {
			Courses []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"courses"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.get(ctx, token, c.BaseURL+"/courses?"+q.Encode(), &raw); err != nil {
			return nil, err
		}
		for _, course := range raw.Courses {
			out = append(out, Course{ID: course.ID, Name: course.Name})
		}
		if raw.NextPageToken == "" {
			break
		}
		pageToken = raw.NextPageToken
	}
	return out, nil
}

// ListCourseWork returns one course's assignments, due dates resolved in loc.
func (c *Client) ListCourseWork(ctx context.Context, token, courseID string, loc *time.Location) ([]Assignment, error) {
	var out []Assignment
	pageToken := ""
	for {
		q := url.Values{"courseWorkStates": {"PUBLISHED"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var raw struct {
			CourseWork []gCourseWork `json:"courseWork"`
			NextPage   string        `json:"nextPageToken"`
		}
		if err := c.get(ctx, token, c.BaseURL+"/courses/"+courseID+"/courseWork?"+q.Encode(), &raw); err != nil {
			return nil, err
		}
		for _, w := range raw.CourseWork {
			out = append(out, w.toAssignment(courseID, loc))
		}
		if raw.NextPage == "" {
			break
		}
		pageToken = raw.NextPage
	}
	return out, nil
}

type gDate struct {
	Year, Month, Day int
}

type gTime struct {
	Hours, Minutes int
}

type gCourseWork struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	AlternateLink string `json:"alternateLink"`
	DueDate       *gDate `json:"dueDate"`
	DueTime       *gTime `json:"dueTime"`
}

func (w gCourseWork) toAssignment(courseID string, loc *time.Location) Assignment {
	a := Assignment{ID: w.ID, CourseID: courseID, Title: w.Title, Link: w.AlternateLink}
	if w.DueDate != nil {
		hours, minutes := 23, 59 // Classroom defaults an unset dueTime to end of day
		if w.DueTime != nil {
			hours, minutes = w.DueTime.Hours, w.DueTime.Minutes
		}
		due := time.Date(w.DueDate.Year, time.Month(w.DueDate.Month), w.DueDate.Day, hours, minutes, 0, 0, loc)
		a.DueAt = &due
	}
	return a
}

func (c *Client) get(ctx context.Context, token, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return redact.Secret(err, token)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return redact.Secret(err, token)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("classroom GET %s: status %d: %s", u, resp.StatusCode, trimBody(body))
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, out)
}

func trimBody(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "…"
	}
	return string(b)
}
