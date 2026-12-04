package telegram

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMessageFromUpdateReplyAuthorAndTextMentions(t *testing.T) {
	var incoming tgIncomingMessage
	raw := `{"message_id":42,"date":1767268800,"text":"Привет, Аня", "from":{"id":1},"chat":{"id":-1,"type":"group"},"reply_to_message":{"message_id":41,"text":"привет","from":{"id":2,"first_name":"Бек"}},"entities":[{"type":"text_mention","user":{"id":3,"first_name":"Аня"}},{"type":"mention"},{"type":"text_mention"}],"caption_entities":[{"type":"text_mention","user":{"id":4,"username":"dan"}}]}`
	if err := json.Unmarshal([]byte(raw), &incoming); err != nil {
		t.Fatal(err)
	}
	msg, ok := messageFromUpdate(&incoming, time.Time{})
	if !ok || msg.ReplyAuthor.ID != 2 || msg.ReplyAuthor.FirstName != "Бек" {
		t.Fatalf("reply author = %+v", msg.ReplyAuthor)
	}
	if len(msg.MentionedUsers) != 2 || msg.MentionedUsers[0].ID != 3 || msg.MentionedUsers[1].ID != 4 {
		t.Fatalf("mentions = %+v", msg.MentionedUsers)
	}
}
