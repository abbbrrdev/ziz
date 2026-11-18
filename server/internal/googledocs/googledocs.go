// Package googledocs talks to the Google Docs REST API on behalf of one
// connected Google account at a time (see internal/google for the OAuth
// side and the token itself) — задача 46 (документы по образцу): create
// the generated document with reasonable formatting (a right-aligned
// header, a centered title, a signature line) instead of one unstyled
// blob of text.
package googledocs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

type Client struct {
	HTTP    *http.Client
	BaseURL string // https://docs.googleapis.com/v1
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}, BaseURL: "https://docs.googleapis.com/v1"}
}

// Doc is a generated document's content, structured enough to apply
// reasonable formatting — задача 46 п.5: шапка-адресат справа, заголовок
// по центру, тело, подпись.
type Doc struct {
	Title          string   // the Drive file title (not necessarily shown in the body)
	HeaderRight    string   // right-aligned block at the top (addressee), may be empty
	Heading        string   // centered heading below the header (e.g. "СЛУЖЕБНАЯ ЗАПИСКА")
	Body           []string // body paragraphs, left-aligned, in order
	SignatureLeft  string   // e.g. "Исполнитель: _______________"
	SignatureRight string   // e.g. "Дата: 12.11.2026" — joined to SignatureLeft with a tab
}

// Create makes a new empty Google Doc and returns its document id.
func (c *Client) Create(ctx context.Context, token, title string) (string, error) {
	var out struct {
		DocumentID string `json:"documentId"`
	}
	body, _ := json.Marshal(map[string]string{"title": title})
	if err := c.do(ctx, token, http.MethodPost, c.BaseURL+"/documents", body, &out); err != nil {
		return "", err
	}
	if out.DocumentID == "" {
		return "", fmt.Errorf("Google Docs не вернул id документа")
	}
	return out.DocumentID, nil
}

// Fill inserts doc's content into an empty document just created by
// Create, with formatting requests for the header/heading paragraphs.
func (c *Client) Fill(ctx context.Context, token, documentID string, doc Doc) error {
	text, ranges := layout(doc)
	requests := []map[string]any{
		{"insertText": map[string]any{
			"location": map[string]any{"index": 1},
			"text":     text,
		}},
	}
	for _, r := range ranges {
		requests = append(requests, r.request())
	}
	body, _ := json.Marshal(map[string]any{"requests": requests})
	return c.do(ctx, token, http.MethodPost, c.BaseURL+"/documents/"+documentID+":batchUpdate", body, nil)
}

// URL is the document's normal editing link.
func URL(documentID string) string {
	return "https://docs.google.com/document/d/" + documentID + "/edit"
}

// styledRange is one paragraph's alignment request, in terms of the final
// text's own character offsets.
type styledRange struct {
	start, end int
	alignment  string // "START" | "CENTER" | "END"
}

func (r styledRange) request() map[string]any {
	return map[string]any{
		"updateParagraphStyle": map[string]any{
			"range":          map[string]any{"startIndex": r.start, "endIndex": r.end},
			"paragraphStyle": map[string]any{"alignment": r.alignment},
			"fields":         "alignment",
		},
	}
}

// layout concatenates doc's parts into one string and records which
// paragraph ranges need non-default alignment. Google Docs indices are
// UTF-16 code units, 1-based (index 0 is the document's own implicit
// start) — paragraphs are tracked by byte offsets into text re-measured in
// UTF-16 length, since Cyrillic text is all within the BMP and one rune
// here is always one UTF-16 unit, but math is still done in units, not bytes.
func layout(doc Doc) (string, []styledRange) {
	var b strings.Builder
	var ranges []styledRange
	pos := 1 // Docs' insertion index starts at 1

	writeParagraph := func(s, alignment string) {
		if s == "" {
			return
		}
		start := pos
		b.WriteString(s)
		b.WriteString("\n")
		pos += utf16Len(s) + 1
		if alignment != "" {
			ranges = append(ranges, styledRange{start: start, end: pos - 1, alignment: alignment})
		}
	}

	writeParagraph(doc.HeaderRight, "END")
	if doc.HeaderRight != "" {
		writeParagraph("", "") // blank line after the header
		pos++
		b.WriteString("\n")
	}
	writeParagraph(doc.Heading, "CENTER")
	if doc.Heading != "" {
		b.WriteString("\n")
		pos++
	}
	for _, p := range doc.Body {
		writeParagraph(p, "START")
		b.WriteString("\n")
		pos++
	}
	sig := strings.TrimRight(doc.SignatureLeft+"\t"+doc.SignatureRight, "\t")
	writeParagraph(sig, "START")
	return b.String(), ranges
}

// utf16Len is the length Google Docs' own indices count in — UTF-16 code
// units, not bytes or runes (a rune outside the BMP, none expected in
// Russian/Kazakh/Latin text here, would count as 2).
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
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
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var apiErr struct {
			Error struct {
				Message string `json:"message"`
				Status  string `json:"status"`
			} `json:"error"`
		}
		_ = json.Unmarshal(respBody, &apiErr)
		msg := apiErr.Error.Message
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("Google Docs: %s", msg)
	}
	if out != nil {
		return json.Unmarshal(respBody, out)
	}
	return nil
}
