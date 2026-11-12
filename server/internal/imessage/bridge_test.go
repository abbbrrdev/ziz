package imessage

import (
	"context"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Builds a chat.db with the columns Ziz reads (same names/types as macOS) and checks the poller.
func TestPollFakeChatDB(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	db := filepath.Join(t.TempDir(), "chat.db")
	body := hex.EncodeToString(archive("из attributedBody"))
	schema := `
CREATE TABLE handle (ROWID INTEGER PRIMARY KEY, id TEXT);
CREATE TABLE chat (ROWID INTEGER PRIMARY KEY, guid TEXT, style INTEGER);
CREATE TABLE message (ROWID INTEGER PRIMARY KEY, guid TEXT, text TEXT, attributedBody BLOB, handle_id INTEGER,
  service TEXT, date INTEGER, is_from_me INTEGER, item_type INTEGER, associated_message_type INTEGER, thread_originator_guid TEXT);
CREATE TABLE chat_message_join (chat_id INTEGER, message_id INTEGER);
CREATE TABLE attachment (ROWID INTEGER PRIMARY KEY, filename TEXT, mime_type TEXT);
CREATE TABLE message_attachment_join (message_id INTEGER, attachment_id INTEGER);
INSERT INTO handle VALUES (1,'+77713061616');
INSERT INTO chat VALUES (1,'chat-one',45),(2,'chat-group',43);
INSERT INTO message VALUES
 (1,'g1','старое',NULL,1,'iMessage',784000000000000000,0,0,0,NULL),
 (2,'g2','хочу в кино',NULL,1,'iMessage',784000000000000000,0,0,0,NULL),
 (3,'g3',NULL,X'` + body + `',1,'iMessage',784000000000000000,0,0,0,NULL),
 (4,'g4','мой ответ',NULL,1,'iMessage',784000000000000000,1,0,0,NULL),
 (5,'g5','❤️ tapback',NULL,1,'iMessage',784000000000000000,0,0,2000,NULL),
 (6,'g6','групповой',NULL,1,'iMessage',784000000000000000,0,0,0,NULL);
INSERT INTO chat_message_join VALUES (1,1),(1,2),(1,3),(1,4),(1,5),(2,6);`
	if out, err := exec.Command("sqlite3", db, schema).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}

	b := &Bridge{DBPath: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if max, err := b.MaxRowID(context.Background()); err != nil || max != 6 {
		t.Fatalf("max=%d err=%v", max, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range b.Poll(ctx, 1, 50*time.Millisecond) {
		got = append(got, m)
		if len(got) == 2 {
			break
		}
	}
	if len(got) != 2 || got[0].Text != "хочу в кино" || got[1].Text != "из attributedBody" || got[1].Handle != "+77713061616" {
		t.Fatalf("got %+v", got)
	}
}

func TestPollIncludesGroupOnlyWhenEnabled(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	db := filepath.Join(t.TempDir(), "chat.db")
	schema := `
CREATE TABLE handle (ROWID INTEGER PRIMARY KEY, id TEXT);
CREATE TABLE chat (ROWID INTEGER PRIMARY KEY, guid TEXT, style INTEGER);
CREATE TABLE message (ROWID INTEGER PRIMARY KEY, guid TEXT, text TEXT, attributedBody BLOB, handle_id INTEGER, service TEXT, date INTEGER, is_from_me INTEGER, item_type INTEGER, associated_message_type INTEGER, thread_originator_guid TEXT);
CREATE TABLE chat_message_join (chat_id INTEGER, message_id INTEGER);
CREATE TABLE attachment (ROWID INTEGER PRIMARY KEY, filename TEXT, mime_type TEXT);
CREATE TABLE message_attachment_join (message_id INTEGER, attachment_id INTEGER);
INSERT INTO handle VALUES (1,'+77713061616');
INSERT INTO chat VALUES (1,'iMessage;+;chat42',43);
INSERT INTO message VALUES (1,'mine','Ziz ответил',NULL,1,'iMessage',784000000000000000,1,0,0,NULL),(2,'reply','Ziz, ещё',NULL,1,'iMessage',784000000000000000,0,0,0,'mine');
INSERT INTO chat_message_join VALUES (1,2);`
	if out, err := exec.Command("sqlite3", db, schema).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	b := &Bridge{DBPath: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), IncludeGroups: true}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for m := range b.Poll(ctx, 0, 10*time.Millisecond) {
		if !m.IsGroup || m.GroupID != "iMessage;+;chat42" || !m.ReplyToZiz || m.ThreadOriginatorGUID != "mine" {
			t.Fatalf("message=%+v", m)
		}
		return
	}
	t.Fatal("no group message")
}

func TestSinceReadsImageAttachmentInMemory(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "receipt.jpg")
	if err := os.WriteFile(imagePath, []byte("image-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "chat.db")
	schema := `
CREATE TABLE handle (ROWID INTEGER PRIMARY KEY, id TEXT);
CREATE TABLE chat (ROWID INTEGER PRIMARY KEY, guid TEXT, style INTEGER);
CREATE TABLE message (ROWID INTEGER PRIMARY KEY, guid TEXT, text TEXT, attributedBody BLOB, handle_id INTEGER, service TEXT, date INTEGER, is_from_me INTEGER, item_type INTEGER, associated_message_type INTEGER, thread_originator_guid TEXT);
CREATE TABLE chat_message_join (chat_id INTEGER, message_id INTEGER);
CREATE TABLE attachment (ROWID INTEGER PRIMARY KEY, filename TEXT, mime_type TEXT);
CREATE TABLE message_attachment_join (message_id INTEGER, attachment_id INTEGER);
INSERT INTO handle VALUES (1,'+77713061616');
INSERT INTO chat VALUES (1,'chat-one',45);
INSERT INTO message VALUES (1,'g1','мой чек',NULL,1,'iMessage',784000000000000000,0,0,0,NULL);
INSERT INTO chat_message_join VALUES (1,1);
INSERT INTO attachment VALUES (1,'file://` + imagePath + `','image/jpeg');
INSERT INTO message_attachment_join VALUES (1,1);`
	if out, err := exec.Command("sqlite3", db, schema).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	b := &Bridge{DBPath: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	got, err := b.since(context.Background(), 0)
	if err != nil || len(got) != 1 || string(got[0].Image) != "image-bytes" || got[0].ImageMIME != "image/jpeg" {
		t.Fatalf("messages=%+v err=%v", got, err)
	}
}
