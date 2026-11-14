package gtasks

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

func TestList(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("showCompleted") != "false" {
			t.Fatalf("showCompleted=%q", r.URL.Query().Get("showCompleted"))
		}
		json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
			{"id": "t1", "title": "Купить подарок", "status": "needsAction", "due": "2026-11-20T00:00:00.000Z"},
			{"id": "t2", "title": "Без срока", "status": "needsAction"},
		}})
	})
	c := testClient(t, mux)

	tasks, err := c.List(context.Background(), "tok", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 || tasks[0].Title != "Купить подарок" || tasks[0].Due == nil {
		t.Fatalf("%+v", tasks)
	}
	if tasks[1].Due != nil {
		t.Fatalf("task without due should have nil Due: %+v", tasks[1])
	}
}

func TestAdd(t *testing.T) {
	mux := http.NewServeMux()
	var gotBody map[string]any
	mux.HandleFunc("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		json.NewEncoder(w).Encode(map[string]any{"id": "t3", "title": gotBody["title"], "status": "needsAction", "due": gotBody["due"]})
	})
	c := testClient(t, mux)

	due := time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)
	task, err := c.Add(context.Background(), "tok", "Купить подарок", "", &due)
	if err != nil {
		t.Fatal(err)
	}
	if task.ID != "t3" || task.Title != "Купить подарок" || task.Due == nil {
		t.Fatalf("%+v", task)
	}
	if gotBody["due"] != "2026-11-20T00:00:00Z" {
		t.Fatalf("due sent to Google should be date-only midnight UTC, got %v", gotBody["due"])
	}
}

func TestComplete(t *testing.T) {
	mux := http.NewServeMux()
	var gotStatus string
	mux.HandleFunc("PATCH /tasks/t1", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Status string }
		json.NewDecoder(r.Body).Decode(&in)
		gotStatus = in.Status
		json.NewEncoder(w).Encode(map[string]any{"id": "t1", "title": "Купить подарок", "status": "completed"})
	})
	c := testClient(t, mux)

	task, err := c.Complete(context.Background(), "tok", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if gotStatus != "completed" || !task.Completed {
		t.Fatalf("status=%q task=%+v", gotStatus, task)
	}
}
