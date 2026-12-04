package main

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestWhatsAppGroupTriggersAreStrict(t *testing.T) {
	if startsWithZiz("обычный разговор") || startsWithZiz("ziz привет") {
		t.Fatal("ordinary text addressed Ziz")
	}
	for _, text := range []string{"Ziz, привет", "Зиз: привет"} {
		if !startsWithZiz(text) {
			t.Fatalf("%q was not addressed", text)
		}
	}
	self, _ := types.ParseJID("77070000000@s.whatsapp.net")
	mention := &waE2E.ContextInfo{MentionedJID: []string{self.String()}}
	if !mentionedSelf(mention, self) {
		t.Fatal("own mention not recognized")
	}
	quote := &waE2E.ContextInfo{Participant: proto.String(self.String())}
	if !quotedSelf(quote, self) {
		t.Fatal("reply to self not recognized")
	}
}

func TestWhatsAppTextAndAuthor(t *testing.T) {
	text, contextInfo := whatsappText(&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("Ziz, привет")}})
	if text != "Ziz, привет" || contextInfo != nil {
		t.Fatalf("text=%q context=%#v", text, contextInfo)
	}
	sender, _ := types.ParseJID("77070000001@s.whatsapp.net")
	if got := waAuthorHandle(types.MessageInfo{MessageSource: types.MessageSource{Sender: sender}}); got != "wa:77070000001@s.whatsapp.net" {
		t.Fatalf("author=%q", got)
	}
}

func TestWhatsAppDisplayName(t *testing.T) {
	for input, want := range map[string]string{"": "", " . ": "", " Аня ": "Аня", "A.": "A."} {
		if got := waDisplayName(input); got != want {
			t.Errorf("waDisplayName(%q) = %q, want %q", input, got, want)
		}
	}
}
