// Package mail talks to the Gmail REST API on behalf of one connected
// Google account at a time (see internal/google for the OAuth side):
// searching, reading plain-text bodies, drafting and sending replies, and
// listing what changed since a given history id.
//
// Later a mail.Provider interface should let an IMAP implementation (for
// mail.ru / Yandex, task says: app password through a one-time web form,
// never typed into chat) sit next to this Gmail client; nothing here is
// Gmail-specific in its shape (Message/Full/Draft), so that refactor is just
// extracting an interface around Client.
package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

const maxBodyChars = 4000

// Message is a lightweight summary, enough for search results and lists.
type Message struct {
	ID       string    `json:"id"`
	ThreadID string    `json:"thread_id"`
	From     string    `json:"from"`
	Subject  string    `json:"subject"`
	Date     time.Time `json:"date"`
	Snippet  string    `json:"snippet"`
	Labels   []string  `json:"labels"`
}

// Full is a message with its plain-text body and the headers needed to
// reply in the same thread.
type Full struct {
	Message
	To         string `json:"to"`
	Body       string `json:"body"` // plain text, no HTML, truncated to ~4000 chars, no attachments
	MessageID  string `json:"-"`    // RFC "Message-ID" header, for In-Reply-To
	References string `json:"-"`    // RFC "References" header, carried forward
}

// Draft is a reply to create. ThreadID/InReplyTo/References keep it in the
// original conversation; leave them empty to start a new thread.
type Draft struct {
	To, Subject, Body               string
	ThreadID, InReplyTo, References string
}

type Client struct {
	HTTP    *http.Client
	BaseURL string // https://gmail.googleapis.com/gmail/v1/users/me
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 20 * time.Second}, BaseURL: "https://gmail.googleapis.com/gmail/v1/users/me"}
}

// Search runs a Gmail q-syntax query ("from:kaspi.kz", "is:unread newer_than:2d")
// and returns up to limit messages, most recent first (Gmail's own order).
func (c *Client) Search(ctx context.Context, token, q string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 10
	}
	var list struct {
		Messages []struct {
			ID       string `json:"id"`
			ThreadID string `json:"threadId"`
		} `json:"messages"`
	}
	q2 := url.Values{"q": {q}, "maxResults": {strconv.Itoa(limit)}}
	if err := c.get(ctx, token, c.BaseURL+"/messages?"+q2.Encode(), &list); err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(list.Messages))
	for _, m := range list.Messages {
		meta, err := c.getMeta(ctx, token, m.ID)
		if err != nil {
			return nil, fmt.Errorf("message %s: %w", m.ID, err)
		}
		out = append(out, meta)
	}
	return out, nil
}

// getMeta fetches headers + snippet + labels only (no body), cheap enough to
// call once per search result.
func (c *Client) getMeta(ctx context.Context, token, id string) (Message, error) {
	var raw gmailMessage
	q := url.Values{"format": {"metadata"}, "metadataHeaders": {"Subject", "From", "Date"}}
	if err := c.get(ctx, token, c.BaseURL+"/messages/"+id+"?"+q.Encode(), &raw); err != nil {
		return Message{}, err
	}
	return raw.toMessage(), nil
}

// Get fetches the full message: plain-text body (HTML stripped away,
// attachments skipped, truncated to ~4000 characters) plus the headers
// needed to build a same-thread reply.
func (c *Client) Get(ctx context.Context, token, id string) (*Full, error) {
	var raw gmailMessage
	if err := c.get(ctx, token, c.BaseURL+"/messages/"+id+"?format=full", &raw); err != nil {
		return nil, err
	}
	f := &Full{Message: raw.toMessage()}
	for _, h := range raw.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "to":
			f.To = h.Value
		case "message-id":
			f.MessageID = h.Value
		case "references":
			f.References = h.Value
		}
	}
	body := plainTextBody(raw.Payload)
	if len(body) > maxBodyChars {
		body = body[:maxBodyChars] + fmt.Sprintf("… (письмо длиннее, обрезано; всего %d символов)", len(body))
	}
	f.Body = strings.TrimSpace(body)
	return f, nil
}

// CreateDraft makes a reply draft in the same thread (if ThreadID is set)
// with correct In-Reply-To/References headers, and returns its id.
func (c *Client) CreateDraft(ctx context.Context, token string, d Draft) (string, error) {
	raw := buildRaw(d)
	body, err := json.Marshal(map[string]any{"message": map[string]any{
		"threadId": d.ThreadID,
		"raw":      raw,
	}})
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, token, http.MethodPost, c.BaseURL+"/drafts", body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// SendDraft sends a previously created draft. Call only after the person
// explicitly confirmed the content in chat.
func (c *Client) SendDraft(ctx context.Context, token, draftID string) error {
	body, _ := json.Marshal(map[string]string{"id": draftID})
	return c.do(ctx, token, http.MethodPost, c.BaseURL+"/drafts/send", body, nil)
}

// Profile returns the account's current history id (a starting point for
// History, so a freshly connected account isn't flooded with old mail) and
// its email address.
func (c *Client) Profile(ctx context.Context, token string) (historyID, email string, err error) {
	var raw struct {
		EmailAddress string `json:"emailAddress"`
		HistoryID    string `json:"historyId"`
	}
	if err := c.get(ctx, token, c.BaseURL+"/profile", &raw); err != nil {
		return "", "", err
	}
	return raw.HistoryID, raw.EmailAddress, nil
}

// History lists ids of messages added since startHistoryID, and the new
// history id to pass next time. Gmail expires old history ids (typically
// after ~a week); callers should re-seed from Profile when that happens.
func (c *Client) History(ctx context.Context, token, startHistoryID string) (messageIDs []string, newHistoryID string, err error) {
	newHistoryID = startHistoryID
	pageToken := ""
	for {
		q := url.Values{"startHistoryId": {startHistoryID}, "historyTypes": {"messageAdded"}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var raw struct {
			History []struct {
				MessagesAdded []struct {
					Message struct {
						ID string `json:"id"`
					} `json:"message"`
				} `json:"messagesAdded"`
			} `json:"history"`
			HistoryID     string `json:"historyId"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.get(ctx, token, c.BaseURL+"/history?"+q.Encode(), &raw); err != nil {
			return nil, "", err
		}
		for _, h := range raw.History {
			for _, m := range h.MessagesAdded {
				messageIDs = append(messageIDs, m.Message.ID)
			}
		}
		if raw.HistoryID != "" {
			newHistoryID = raw.HistoryID
		}
		if raw.NextPageToken == "" {
			break
		}
		pageToken = raw.NextPageToken
	}
	return messageIDs, newHistoryID, nil
}

// ---- Gmail wire format ----

type gmailHeader struct{ Name, Value string }

type gmailPart struct {
	MimeType string        `json:"mimeType"`
	Filename string        `json:"filename"`
	Headers  []gmailHeader `json:"headers"`
	Body     struct {
		Data string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

type gmailMessage struct {
	ID           string    `json:"id"`
	ThreadID     string    `json:"threadId"`
	LabelIds     []string  `json:"labelIds"`
	Snippet      string    `json:"snippet"`
	InternalDate string    `json:"internalDate"`
	Payload      gmailPart `json:"payload"`
}

func (m gmailMessage) toMessage() Message {
	out := Message{ID: m.ID, ThreadID: m.ThreadID, Snippet: m.Snippet, Labels: m.LabelIds}
	for _, h := range m.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "from":
			out.From = h.Value
		case "subject":
			out.Subject = h.Value
		}
	}
	if ms, err := strconv.ParseInt(m.InternalDate, 10, 64); err == nil {
		out.Date = time.UnixMilli(ms)
	}
	return out
}

// plainTextBody walks the MIME tree depth-first, preferring a text/plain
// part (skipping anything with a filename — that's an attachment). Falling
// back to text/html (tags stripped) only when there is no plain part at all.
func plainTextBody(p gmailPart) string {
	if plain, ok := findPart(p, "text/plain"); ok {
		return decodeBody(plain.Body.Data)
	}
	if html, ok := findPart(p, "text/html"); ok {
		return stripHTML(decodeBody(html.Body.Data))
	}
	return ""
}

func findPart(p gmailPart, mime string) (gmailPart, bool) {
	if p.Filename == "" && strings.HasPrefix(p.MimeType, mime) && p.Body.Data != "" {
		return p, true
	}
	for _, child := range p.Parts {
		if found, ok := findPart(child, mime); ok {
			return found, true
		}
	}
	return gmailPart{}, false
}

func decodeBody(data string) string {
	if data == "" {
		return ""
	}
	b, err := base64.URLEncoding.WithPadding(base64.NoPadding).DecodeString(data)
	if err != nil {
		if b, err = base64.StdEncoding.DecodeString(data); err != nil {
			return ""
		}
	}
	return string(b)
}

func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	out := b.String()
	out = strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'").Replace(out)
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.Join(lines, "\n")
}

// buildRaw assembles an RFC 2822 message and returns it base64url-encoded,
// as Gmail's drafts.create wants it.
func buildRaw(d Draft) string {
	var b bytes.Buffer
	if d.To != "" {
		fmt.Fprintf(&b, "To: %s\r\n", d.To)
	}
	fmt.Fprintf(&b, "Subject: %s\r\n", encodeHeader(replySubject(d.Subject)))
	if d.InReplyTo != "" {
		fmt.Fprintf(&b, "In-Reply-To: %s\r\n", d.InReplyTo)
	}
	refs := d.References
	if d.InReplyTo != "" && !strings.Contains(refs, d.InReplyTo) {
		refs = strings.TrimSpace(refs + " " + d.InReplyTo)
	}
	if refs != "" {
		fmt.Fprintf(&b, "References: %s\r\n", refs)
	}
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(d.Body)
	return base64.URLEncoding.EncodeToString(b.Bytes())
}

func replySubject(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "re:") {
		return s
	}
	return "Re: " + s
}

// encodeHeader RFC2047-encodes a header value when it has non-ASCII bytes
// (Cyrillic subjects); plain ASCII passes through unchanged.
func encodeHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	return s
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
		return fmt.Errorf("gmail %s %s: status %d: %s", method, u, resp.StatusCode, trimBody(respBody))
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
