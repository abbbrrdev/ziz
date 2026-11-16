// Package imessage connects Ziz to Apple Messages on this Mac:
// it reads incoming messages from ~/Library/Messages/chat.db (read-only,
// via the system sqlite3) and sends replies through AppleScript.
//
// Requirements on the Mac:
//   - Messages signed in with Ziz's own Apple ID;
//   - Full Disk Access for the app that runs ziz (Terminal / iTerm / the binary);
//   - Automation permission "control Messages" (macOS asks on the first send).
package imessage

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/render"
)

// Message is one incoming iMessage/SMS from a 1:1 chat.
type Message struct {
	RowID                int64
	GUID                 string
	Handle               string // phone number or email of the sender
	Text                 string
	Service              string // "iMessage" | "SMS" | "RCS"
	At                   time.Time
	GroupID              string // chat.guid for style 43 only
	IsGroup, ReplyToZiz  bool
	ThreadOriginatorGUID string
	QuotedText           string
	// Image is a short-lived attachment read in memory from Messages' file.
	// The bridge never copies it into its database or a Ziz data directory.
	Image     []byte
	ImageMIME string
}

type Bridge struct {
	DBPath        string
	Log           *slog.Logger
	IncludeGroups bool // false until the task-6 relay is available
	// runImageCommand is test-only injection for the macOS sips conversion.
	// Nil uses the real executable.
	runImageCommand func(context.Context, string, ...string) error
}

// appleEpoch is 2001-01-01, the zero point of chat.db timestamps.
var appleEpoch = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// Check verifies that chat.db is readable and AppleScript is available.
func (b *Bridge) Check(ctx context.Context) error {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		return errors.New("sqlite3 not found (it ships with macOS — are you on a Mac?)")
	}
	if _, err := exec.LookPath("osascript"); err != nil {
		return errors.New("osascript not found (iMessage works only on macOS)")
	}
	if _, err := b.MaxRowID(ctx); err != nil {
		return fmt.Errorf("cannot read %s — give Full Disk Access to the app running ziz "+
			"(System Settings → Privacy & Security → Full Disk Access): %w", b.DBPath, err)
	}
	return nil
}

// MaxRowID returns the newest message ROWID (used to skip history on first start).
func (b *Bridge) MaxRowID(ctx context.Context) (int64, error) {
	var rows []struct {
		Max *int64 `json:"m"`
	}
	if err := b.query(ctx, "SELECT MAX(ROWID) AS m FROM message;", &rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 || rows[0].Max == nil {
		return 0, nil
	}
	return *rows[0].Max, nil
}

// Poll yields new incoming messages after cursor, every interval, until ctx ends.
// The caller saves msg.RowID as the new cursor after handling each message.
func (b *Bridge) Poll(ctx context.Context, cursor int64, interval time.Duration) iter.Seq[Message] {
	return func(yield func(Message) bool) {
		t := time.NewTicker(interval)
		defer t.Stop()
		seen := map[string]bool{}
		for {
			msgs, err := b.since(ctx, cursor)
			if err != nil && ctx.Err() == nil {
				b.Log.Warn("imessage: poll failed", "err", err)
			}
			for _, m := range msgs {
				cursor = max(cursor, m.RowID)
				if m.GUID != "" && seen[m.GUID] {
					continue
				}
				seen[m.GUID] = true
				if !yield(m) {
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}
}

// ReadSince reads the next batch after cursor. It is exported for the relay,
// which must save its cursor only after the server acknowledges each message.
func (b *Bridge) ReadSince(ctx context.Context, cursor int64) ([]Message, error) {
	styles := "COALESCE(c.style, 45) = 45"
	if b.IncludeGroups {
		styles = "COALESCE(c.style, 45) IN (43, 45)"
	}
	q := fmt.Sprintf(`
SELECT DISTINCT m.ROWID AS id, m.guid AS guid, h.id AS handle, m.text AS text,
       hex(m.attributedBody) AS body, m.service AS service, m.date AS date,
       c.guid AS chat_guid, c.style AS chat_style, m.thread_originator_guid AS thread_guid,
       (SELECT om.text FROM message om WHERE om.guid = m.thread_originator_guid LIMIT 1) AS quoted_text,
       EXISTS(SELECT 1 FROM message om WHERE om.guid = m.thread_originator_guid AND om.is_from_me = 1) AS reply_to_me,
       (SELECT a.filename FROM attachment a JOIN message_attachment_join maj ON maj.attachment_id = a.ROWID WHERE maj.message_id = m.ROWID LIMIT 1) AS image_path,
       (SELECT a.mime_type FROM attachment a JOIN message_attachment_join maj ON maj.attachment_id = a.ROWID WHERE maj.message_id = m.ROWID LIMIT 1) AS image_mime
FROM message m
JOIN handle h ON h.ROWID = m.handle_id
LEFT JOIN chat_message_join cmj ON cmj.message_id = m.ROWID
LEFT JOIN chat c ON c.ROWID = cmj.chat_id
WHERE m.ROWID > %d AND m.is_from_me = 0 AND m.item_type = 0
  AND m.associated_message_type = 0 AND %s
ORDER BY m.ROWID LIMIT 50;`, cursor, styles)

	var rows []struct {
		ID         int64   `json:"id"`
		GUID       string  `json:"guid"`
		Handle     string  `json:"handle"`
		Text       *string `json:"text"`
		Body       string  `json:"body"`
		Service    string  `json:"service"`
		Date       int64   `json:"date"`
		ChatGUID   *string `json:"chat_guid"`
		ChatStyle  *int64  `json:"chat_style"`
		ThreadGUID *string `json:"thread_guid"`
		QuotedText *string `json:"quoted_text"`
		ReplyToMe  int64   `json:"reply_to_me"`
		ImagePath  *string `json:"image_path"`
		ImageMIME  *string `json:"image_mime"`
	}
	if err := b.query(ctx, q, &rows); err != nil {
		return nil, err
	}

	out := make([]Message, 0, len(rows))
	for _, r := range rows {
		text := ""
		if r.Text != nil {
			text = *r.Text
		}
		if strings.TrimSpace(text) == "" && r.Body != "" {
			if raw, err := hex.DecodeString(r.Body); err == nil {
				text = decodeAttributedBody(raw)
			}
		}
		text = strings.TrimSpace(strings.ReplaceAll(text, "￼", "")) // drop attachment placeholders
		message := Message{
			RowID: r.ID, GUID: r.GUID, Handle: r.Handle, Text: text,
			Service: r.Service, At: appleTime(r.Date),
		}
		if r.ChatStyle != nil && *r.ChatStyle == 43 && r.ChatGUID != nil {
			message.IsGroup, message.GroupID = true, *r.ChatGUID
			message.ReplyToZiz = r.ReplyToMe != 0
		}
		if r.ThreadGUID != nil {
			message.ThreadOriginatorGUID = *r.ThreadGUID
		}
		if r.QuotedText != nil {
			message.QuotedText = *r.QuotedText
		}
		if r.ImagePath != nil && isImageAttachment(*r.ImagePath, value(r.ImageMIME)) {
			message.ImageMIME = imageMIME(value(r.ImageMIME), *r.ImagePath)
			if image, mime, err := b.readIncomingImage(ctx, *r.ImagePath, message.ImageMIME); err == nil {
				message.Image, message.ImageMIME = image, mime
			} else {
				b.Log.Warn("imessage: read image attachment", "message", r.ID, "mime", message.ImageMIME, "err", err)
			}
		}
		out = append(out, message)
	}
	return out, nil
}

func (b *Bridge) since(ctx context.Context, cursor int64) ([]Message, error) {
	return b.ReadSince(ctx, cursor)
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func isImageAttachment(raw, mime string) bool {
	if strings.HasPrefix(strings.ToLower(mime), "image/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(raw)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".heic", ".heif":
		return true
	default:
		return false
	}
}

func imageMIME(mime, path string) string {
	if strings.HasPrefix(strings.ToLower(mime), "image/") {
		return mime
	}
	if strings.EqualFold(filepath.Ext(path), ".png") {
		return "image/png"
	}
	if strings.EqualFold(filepath.Ext(path), ".gif") {
		return "image/gif"
	}
	if strings.EqualFold(filepath.Ext(path), ".heic") {
		return "image/heic"
	}
	if strings.EqualFold(filepath.Ext(path), ".heif") {
		return "image/heif"
	}
	return "image/jpeg"
}

func readImageAttachment(raw string) ([]byte, error) {
	path, err := imageAttachmentPath(raw)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > 12<<20 {
		return nil, errors.New("image attachment is over 12 MB")
	}
	return os.ReadFile(path)
}

func imageAttachmentPath(raw string) (string, error) {
	path := raw
	if u, err := url.Parse(raw); err == nil && u.Scheme == "file" {
		path, err = url.PathUnescape(u.EscapedPath())
		if err != nil {
			return "", err
		}
		// chat.db normally uses a bare ~/… path, but older rows and tools may
		// turn it into file://~/… or file:///~/…. Preserve the leading tilde
		// in either form before expanding it below.
		if u.Host == "~" {
			path = "~" + path
		} else if strings.HasPrefix(path, "/~/") {
			path = path[1:]
		}
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			return home, nil
		}
		path = filepath.Join(home, path[2:])
	}
	return path, nil
}

func appleTime(v int64) time.Time {
	if v > 1e12 { // nanoseconds since macOS High Sierra
		return appleEpoch.Add(time.Duration(v))
	}
	return appleEpoch.Add(time.Duration(v) * time.Second)
}

func (b *Bridge) query(ctx context.Context, q string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// -readonly: we never write to Messages' database.
	cmd := exec.CommandContext(ctx, "sqlite3", "-json", "-readonly", b.DBPath, q)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sqlite3: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if len(bytes.TrimSpace(stdout.Bytes())) == 0 {
		return nil // no rows
	}
	return json.Unmarshal(stdout.Bytes(), out)
}

// sendScript receives the recipient and the text as argv, so nothing in the
// message can break out of the AppleScript string.
const sendScript = `on run argv
	set recipient to item 1 of argv
	set body to item 2 of argv
	tell application "Messages"
		set svc to 1st account whose service type = iMessage
		send body to participant recipient of svc
	end tell
end run`

const sendGroupScript = `on run argv
	set chatID to item 1 of argv
	set body to item 2 of argv
	tell application "Messages"
		set targetChat to first chat whose id is chatID
		send body to targetChat
	end tell
end run`

const sendFileScript = `on run argv
	set recipient to item 1 of argv
	set f to POSIX file (item 2 of argv)
	tell application "Messages"
		set svc to 1st account whose service type = iMessage
		send f to participant recipient of svc
	end tell
end run`

// Send delivers a text message to a phone number or Apple ID email.
func (b *Bridge) Send(ctx context.Context, to, text string) error {
	return osascript(ctx, sendScript, to, render.Plain(text))
}

// SendGroup sends to the durable chat guid (style 43), not to one member.
func (b *Bridge) SendGroup(ctx context.Context, chatID, text string) error {
	return osascript(ctx, sendGroupScript, chatID, render.Plain(text))
}

// SendFile delivers a file (e.g. a ticket .pkpass or QR image) by absolute path.
func (b *Bridge) SendFile(ctx context.Context, to, path string) error {
	return osascript(ctx, sendFileScript, to, path)
}

// SendPhoto sends an image held only in memory. Messages' AppleScript API
// needs a file URL, so it is written to a private temporary file solely for
// the send and removed immediately afterwards. Messages has no attachment
// captions, therefore a non-empty caption is sent as the following bubble.
func (b *Bridge) SendPhoto(ctx context.Context, to string, image []byte, caption string) error {
	if len(image) == 0 {
		return errors.New("empty iMessage photo")
	}
	if len(image) > 12<<20 {
		return errors.New("iMessage photo is over 12 MB")
	}
	ext := ".jpg"
	switch http.DetectContentType(image) {
	case "image/png":
		ext = ".png"
	case "image/gif":
		ext = ".gif"
	case "image/jpeg":
	default:
		return errors.New("iMessage photo must be JPEG, PNG or GIF")
	}
	f, err := os.CreateTemp("", "ziz-imessage-*"+ext)
	if err != nil {
		return fmt.Errorf("create temporary iMessage photo: %w", err)
	}
	path := f.Name()
	defer os.Remove(path)
	if _, err := f.Write(image); err != nil {
		f.Close()
		return fmt.Errorf("write temporary iMessage photo: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temporary iMessage photo: %w", err)
	}
	if err := b.SendFile(ctx, to, path); err != nil {
		return err
	}
	if strings.TrimSpace(caption) != "" {
		return b.Send(ctx, to, caption)
	}
	return nil
}

// SendDocument delivers an arbitrary file (задача 30's generated
// .xlsx/.docx/.pptx) under its real filename. Unlike SendPhoto this cannot
// use a random temp name: Messages shows and labels the attachment with
// whatever basename the file on disk has, so the file is written into its
// own private temporary directory first.
func (b *Bridge) SendDocument(ctx context.Context, to, filename string, data []byte) error {
	if len(data) == 0 {
		return errors.New("empty iMessage document")
	}
	dir, err := os.MkdirTemp("", "ziz-imessage-doc-*")
	if err != nil {
		return fmt.Errorf("create temporary iMessage document dir: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, filepath.Base(filename))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write temporary iMessage document: %w", err)
	}
	return b.SendFile(ctx, to, path)
}

func osascript(ctx context.Context, script string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// The script comes from stdin ("-"), so every following argument — even a
	// text starting with "-" — is passed to `on run argv`, never parsed as a flag.
	cmd := exec.CommandContext(ctx, "osascript", append([]string{"-"}, args...)...)
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("osascript: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
