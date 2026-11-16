package memory

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIEmbedder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "text-embedding-3-small") {
			t.Fatalf("body = %s", body)
		}
		w.Write([]byte(`{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`))
	}))
	defer srv.Close()
	e := NewOpenAIEmbedder("test-key", "text-embedding-3-small")
	e.BaseURL, e.HTTP = srv.URL, srv.Client()
	got, err := e.Embed(context.Background(), []string{"one", "two"})
	if err != nil || len(got) != 2 || got[0][0] != 1 || got[1][1] != 1 {
		t.Fatalf("embeddings = %#v, %v", got, err)
	}
}

func TestOllamaEmbedder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Write([]byte(`{"embeddings":[[0.1,0.2]]}`))
	}))
	defer srv.Close()
	e := NewOllamaEmbedder(srv.URL, "bge-m3")
	e.HTTP = srv.Client()
	got, err := e.Embed(context.Background(), []string{"привет"})
	if err != nil || len(got) != 1 || len(got[0]) != 2 {
		t.Fatalf("embeddings = %#v, %v", got, err)
	}
}
