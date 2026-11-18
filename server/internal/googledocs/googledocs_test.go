package googledocs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16Slice(s string) []uint16 { return utf16.Encode([]rune(s)) }

func TestCreateReturnsDocumentID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["title"] != "Служебная записка" {
			t.Errorf("title = %q", body["title"])
		}
		w.Write([]byte(`{"documentId":"doc-123"}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	id, err := c.Create(context.Background(), "tok-1", "Служебная записка")
	if err != nil || id != "doc-123" {
		t.Fatalf("Create = %q, %v", id, err)
	}
}

func TestCreateSurfacesAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":{"message":"Insufficient Permission","status":"PERMISSION_DENIED"}}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	_, err := c.Create(context.Background(), "tok-1", "x")
	if err == nil || !strings.Contains(err.Error(), "Insufficient Permission") {
		t.Fatalf("err = %v, want it to surface the API's message", err)
	}
}

func TestFillSendsInsertTextAndAlignmentRequests(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ":batchUpdate") {
			t.Errorf("path = %q, want a :batchUpdate call", r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	doc := Doc{
		HeaderRight:    "Генеральному директору ТОО «Альфа»",
		Heading:        "СЛУЖЕБНАЯ ЗАПИСКА",
		Body:           []string{"Прошу организовать регенерацию картриджей."},
		SignatureLeft:  "Исполнитель: Иванов И.И.",
		SignatureRight: "12.11.2026",
	}
	if err := c.Fill(context.Background(), "tok-1", "doc-123", doc); err != nil {
		t.Fatal(err)
	}
	reqs, _ := gotBody["requests"].([]any)
	if len(reqs) == 0 {
		t.Fatal("no requests sent")
	}
	first, _ := reqs[0].(map[string]any)
	insert, ok := first["insertText"].(map[string]any)
	if !ok {
		t.Fatalf("first request isn't insertText: %#v", first)
	}
	text, _ := insert["text"].(string)
	for _, want := range []string{doc.HeaderRight, doc.Heading, doc.Body[0], "Исполнитель", "12.11.2026"} {
		if !strings.Contains(text, want) {
			t.Errorf("inserted text missing %q: %q", want, text)
		}
	}
	var sawEnd, sawCenter bool
	for _, raw := range reqs[1:] {
		req, _ := raw.(map[string]any)
		style, ok := req["updateParagraphStyle"].(map[string]any)
		if !ok {
			continue
		}
		ps, _ := style["paragraphStyle"].(map[string]any)
		switch ps["alignment"] {
		case "END":
			sawEnd = true
		case "CENTER":
			sawCenter = true
		}
	}
	if !sawEnd || !sawCenter {
		t.Fatalf("missing END/CENTER alignment requests among: %#v", reqs)
	}
}

func TestLayoutRangesPointAtTheCorrectSubstrings(t *testing.T) {
	doc := Doc{
		HeaderRight: "Шапка",
		Heading:     "Заголовок",
		Body:        []string{"Абзац один.", "Абзац два."},
	}
	text, ranges := layout(doc)
	u16 := utf16Slice(text)
	decode := func(r styledRange) string { return string(utf16.Decode(u16[r.start-1 : r.end-1])) }

	var header, heading string
	for _, r := range ranges {
		switch r.alignment {
		case "END":
			header = decode(r)
		case "CENTER":
			heading = decode(r)
		}
	}
	if header != "Шапка" {
		t.Errorf("END range = %q, want %q", header, "Шапка")
	}
	if heading != "Заголовок" {
		t.Errorf("CENTER range = %q, want %q", heading, "Заголовок")
	}
}

func TestURLFormat(t *testing.T) {
	if got := URL("abc123"); got != "https://docs.google.com/document/d/abc123/edit" {
		t.Fatalf("URL = %q", got)
	}
}
