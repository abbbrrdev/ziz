package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivacyPageRendersRealPolicy(t *testing.T) {
	s := testServer()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/privacy")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type = %q, want text/html", ct)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)

	// Mobile layout, no external stylesheet/script/font — everything is inline.
	if !strings.Contains(page, `name="viewport" content="width=device-width, initial-scale=1"`) {
		t.Error("missing mobile viewport meta tag")
	}
	if strings.Contains(page, "http://") || strings.Contains(page, `href="https://`) || strings.Contains(page, `src="https://`) {
		t.Error("page must have zero external dependencies (no http(s) stylesheet/script/font links)")
	}
	if !strings.Contains(page, "<style>") {
		t.Error("expected an inline <style> block, not an external stylesheet")
	}

	// Real policy content — headings, a list item and a table from
	// docs/privacy.md's actual sections, not the old hardcoded placeholder.
	for _, want := range []string{
		"<h1>Политика конфиденциальности Ziz</h1>",
		"<h2>Какие данные собираем</h2>",
		"<li>Не переводит и не держит ваши деньги.</li>",
		"<th>Данные</th>",
		"<td>Мессенджер</td>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %q in rendered page", want)
		}
	}

	// Tables must be horizontally scrollable, not force page-wide zoom-out
	// on a phone.
	if !strings.Contains(page, `class="table-wrap"`) {
		t.Error("tables must sit in a horizontally scrollable wrapper for mobile")
	}

	// The old hardcoded one-paragraph placeholder must be gone.
	if strings.Contains(page, "личный ИИ-помощник одного человека (закрытый тест)") {
		t.Error("old placeholder privacy text is still being served")
	}
}

func TestPrivacyPageIsValidHTML(t *testing.T) {
	s := testServer()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/privacy")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	page := string(body)
	if !strings.HasPrefix(page, "<!doctype html>") {
		t.Error("expected a doctype")
	}
	if strings.Count(page, "<html") != 1 || strings.Count(page, "</html>") != 1 {
		t.Error("expected exactly one html element")
	}
}
