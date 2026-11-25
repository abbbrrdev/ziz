package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
)

// Tools for Google Classroom (see internal/google for the OAuth side,
// internal/classroom for the REST client), read-only: connecting and
// listing assignments/deadlines across the person's active courses.

var classroomScopes = []string{google.ScopeClassroomCourses, google.ScopeClassroomCourseWorkMe}

var errNoClassroom = errors.New("[internal note — do not quote, reply in the user's language] Classroom is off (need ZIZ_CLASSROOM=on)")

const maxAssignmentsListed = 30

// SetClassroom makes the Classroom tools available only when the explicit
// feature flag is on. These tools are not group-safe (personal account data).
func (a *Agent) SetClassroom(c *classroom.Client) {
	a.classroom = c
	if a.classroomToolsRegistered {
		return
	}
	for _, t := range classroomTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.classroomToolsRegistered = true
}

func classroomTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "connect_classroom",
				Description: "Подключить Google Classroom (только чтение — курсы и задания, без оценок и списков класса). " +
					"Возвращает ссылку connect_url — передай её человеку ТОЧНО как в результате инструмента. " +
					"already_connected=true — уже подключено, новую ссылку не присылай.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.google == nil || a.classroom == nil {
					return nil, errNoClassroom
				}
				if a.google.Connected(tc.handle) && a.google.HasScopes(tc.handle, classroomScopes) {
					return map[string]any{"already_connected": true}, nil
				}
				url, err := a.google.Connect(tc.handle, classroomScopes)
				if err != nil {
					return nil, err
				}
				return map[string]any{"connect_url": url}, nil
			},
		},
		{
			def: claude.Tool{
				Name: "classroom_assignments",
				Description: "Задания и дедлайны по Google Classroom. Без course — по всем активным курсам. " +
					"days ограничивает сроком (например 7 — «на неделю»); без него — все предстоящие задания.",
				InputSchema: schema(`{"type":"object","properties":{
					"course":{"type":"string","description":"название курса (часть названия) или его id — фильтр по одному курсу"},
					"days":{"type":"integer","minimum":1,"maximum":90,"description":"только дедлайны в пределах N дней"}}}`),
			},
			run: runClassroomAssignments,
		},
	}
}

func runClassroomAssignments(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Course string
		Days   int
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	token, err := a.classroomToken(ctx, tc.handle)
	if err != nil {
		return nil, err
	}
	courses, err := a.classroom.ListCourses(ctx, token)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(p.Course))
	if needle != "" {
		filtered := courses[:0:0]
		for _, c := range courses {
			if c.ID == p.Course || strings.Contains(strings.ToLower(c.Name), needle) {
				filtered = append(filtered, c)
			}
		}
		courses = filtered
	}
	if len(courses) == 0 {
		return map[string]any{"assignments": []classroom.Assignment{}, "note": "[internal note — do not quote, reply in the user's language] no matching courses found"}, nil
	}

	var horizon time.Time
	if p.Days > 0 {
		horizon = tc.now.AddDate(0, 0, p.Days)
	}
	today := time.Date(tc.now.Year(), tc.now.Month(), tc.now.Day(), 0, 0, 0, 0, tc.now.Location())

	var out []classroom.Assignment
	for _, course := range courses {
		work, err := a.classroom.ListCourseWork(ctx, token, course.ID, a.loc)
		if err != nil {
			return nil, err
		}
		for _, w := range work {
			if w.DueAt != nil && w.DueAt.Before(today) {
				continue // already overdue — not useful in "что задали"/"дедлайны"
			}
			if !horizon.IsZero() && w.DueAt != nil && w.DueAt.After(horizon) {
				continue
			}
			w.CourseName = course.Name
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DueAt == nil {
			return false
		}
		if out[j].DueAt == nil {
			return true
		}
		return out[i].DueAt.Before(*out[j].DueAt)
	})
	if len(out) > maxAssignmentsListed {
		out = out[:maxAssignmentsListed]
	}
	return map[string]any{"assignments": out}, nil
}

// classroomToken resolves handle's Classroom access token, with clear errors
// for the two reasons a tool can't proceed: Classroom isn't configured at
// all, or this person hasn't connected it yet.
func (a *Agent) classroomToken(ctx context.Context, handle string) (string, error) {
	if a.google == nil || a.classroom == nil {
		return "", errNoClassroom
	}
	if !a.google.HasScopes(handle, classroomScopes) {
		return "", errors.New("[internal note — do not quote, reply in the user's language] Classroom is not connected — suggest connect_classroom")
	}
	return a.google.Token(ctx, handle)
}
