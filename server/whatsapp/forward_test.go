package main

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// TestWhatsAppForwardedTextCarriesContextInfo checks the data onMessage
// relies on to call host.IncomingForwarded instead of host.Incoming: a
// forwarded personal message always arrives as ExtendedTextMessage with
// ContextInfo.IsForwarded set, while a plain Conversation (ordinary typed
// text) carries no ContextInfo at all and an ordinary ExtendedTextMessage
// (e.g. a quoted reply) has IsForwarded unset.
func TestWhatsAppForwardedTextCarriesContextInfo(t *testing.T) {
	forwarded := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text:        proto.String("го в кино в субботу?"),
		ContextInfo: &waE2E.ContextInfo{IsForwarded: proto.Bool(true)},
	}}
	text, ctxInfo := whatsappText(forwarded)
	if text != "го в кино в субботу?" || !ctxInfo.GetIsForwarded() {
		t.Fatalf("text=%q forwarded=%v, want forwarded=true", text, ctxInfo.GetIsForwarded())
	}

	ordinaryReply := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text:        proto.String("да, давай"),
		ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("abc")}, // a quote, not a forward
	}}
	text, ctxInfo = whatsappText(ordinaryReply)
	if text != "да, давай" || ctxInfo.GetIsForwarded() {
		t.Fatalf("text=%q forwarded=%v, want forwarded=false", text, ctxInfo.GetIsForwarded())
	}

	plain := &waE2E.Message{Conversation: proto.String("привет")}
	text, ctxInfo = whatsappText(plain)
	if text != "привет" || ctxInfo != nil {
		t.Fatalf("a bare Conversation must carry no ContextInfo: text=%q ctx=%#v", text, ctxInfo)
	}
}
