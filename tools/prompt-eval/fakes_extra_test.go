package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rauan/ziz/internal/watch"
)

func TestNetworkGuards(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://example.com", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer stub.Close()
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	if err := isolateHTTP(stub.URL); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: http.DefaultTransport}
	resp, err := client.Get(stub.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, u := range []string{stub.URL + "/redirect", "http://example.com", "https://example.com"} {
		if resp, err := client.Get(u); err == nil {
			resp.Body.Close()
			t.Fatalf("allowed %s", u)
		}
	}
	model := &http.Client{Transport: hostTransport{scheme: "https", host: "api.openai.com", next: original}}
	for _, u := range []string{stub.URL, "https://example.com", "http://api.openai.com", "https://api.openai.com.example.invalid"} {
		if resp, err := model.Get(u); err == nil {
			resp.Body.Close()
			t.Fatalf("model allowed %s", u)
		}
	}
}

func TestEvalNetworkInitialization(t *testing.T) {
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	stub := stubServer()
	defer stub.Close()
	client, httpClient, tools, err := initEvalNetwork(stub.URL)
	if err != nil {
		t.Fatal(err)
	}
	if client == nil || httpClient == nil || len(tools) != 1 || tools[0].Name != "web_search" {
		t.Fatalf("invalid initialized MCP: %+v", tools)
	}
}

func TestEvalWatchCancelMissing(t *testing.T) {
	w := &evalWatches{items: map[string][]watch.Watch{}}
	matches, err := w.Cancel("owner", "missing")
	if err == nil || matches != nil {
		t.Fatalf("missing watch: matches=%v err=%v", matches, err)
	}
}
