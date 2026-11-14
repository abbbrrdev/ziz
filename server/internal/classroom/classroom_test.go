package classroom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testClient(t *testing.T, mux *http.ServeMux) *Client {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), BaseURL: srv.URL}
}

func TestListCourses(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("studentId") != "me" {
			t.Fatalf("studentId=%q", r.URL.Query().Get("studentId"))
		}
		json.NewEncoder(w).Encode(map[string]any{"courses": []map[string]string{
			{"id": "c1", "name": "Алгебра"}, {"id": "c2", "name": "История"},
		}})
	})
	c := testClient(t, mux)

	courses, err := c.ListCourses(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if len(courses) != 2 || courses[0].Name != "Алгебра" {
		t.Fatalf("%+v", courses)
	}
}

func TestListCourseWorkWithDueDate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /courses/c1/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w1", "title": "Домашка 5", "alternateLink": "https://classroom.google.com/w1",
				"dueDate": map[string]int{"year": 2026, "month": 11, "day": 20},
				"dueTime": map[string]int{"hours": 23, "minutes": 59}},
			{"id": "w2", "title": "Без срока"},
		}})
	})
	c := testClient(t, mux)
	loc, _ := time.LoadLocation("Asia/Almaty")

	work, err := c.ListCourseWork(context.Background(), "tok", "c1", loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(work) != 2 {
		t.Fatalf("%+v", work)
	}
	if work[0].DueAt == nil || work[0].DueAt.Day() != 20 || work[0].DueAt.Location() != loc {
		t.Fatalf("due = %+v", work[0].DueAt)
	}
	if work[1].DueAt != nil {
		t.Fatalf("assignment without a due date should have nil DueAt: %+v", work[1])
	}
}
