package main

import (
	"bytes"
	"context"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

type fakeWhatsAppDocumentClient struct {
	uploaded     []byte
	uploadType   whatsmeow.MediaType
	sentTo       types.JID
	sent         *waE2E.Message
	uploadResult whatsmeow.UploadResponse
}

func (f *fakeWhatsAppDocumentClient) Upload(_ context.Context, data []byte, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	f.uploaded = append([]byte(nil), data...)
	f.uploadType = kind
	return f.uploadResult, nil
}

func (f *fakeWhatsAppDocumentClient) SendMessage(_ context.Context, to types.JID, message *waE2E.Message, _ ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	f.sentTo, f.sent = to, message
	return whatsmeow.SendResponse{}, nil
}

func TestSendWhatsAppDocumentUsesUploadAndDocumentMessage(t *testing.T) {
	data := []byte("pk\x03\x04-fake-xlsx-bytes")
	client := &fakeWhatsAppDocumentClient{uploadResult: whatsmeow.UploadResponse{
		URL: "https://media.example/doc", DirectPath: "/v/t/doc", MediaKey: []byte{1},
		FileEncSHA256: []byte{2}, FileSHA256: []byte{3}, FileLength: uint64(len(data)),
	}}
	to, err := types.ParseJID("77070000001@s.whatsapp.net")
	if err != nil {
		t.Fatal(err)
	}
	filename := "Расходы ноябрь 2026.xlsx"
	if err := sendWhatsAppDocument(context.Background(), client, to, filename, data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(client.uploaded, data) || client.uploadType != whatsmeow.MediaDocument {
		t.Fatalf("upload = %q, %q", client.uploaded, client.uploadType)
	}
	if client.sentTo != to || client.sent == nil || client.sent.DocumentMessage == nil {
		t.Fatalf("sent message = %#v to %s", client.sent, client.sentTo)
	}
	doc := client.sent.DocumentMessage
	if doc.GetFileName() != filename {
		t.Fatalf("filename = %q, want %q", doc.GetFileName(), filename)
	}
	if doc.GetMimetype() != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("mimetype = %q", doc.GetMimetype())
	}
	if doc.GetURL() != client.uploadResult.URL || doc.GetDirectPath() != client.uploadResult.DirectPath || !bytes.Equal(doc.GetMediaKey(), client.uploadResult.MediaKey) {
		t.Fatalf("upload metadata was not copied: %#v", doc)
	}
}

func TestDocumentMimeByExt(t *testing.T) {
	cases := map[string]string{
		"x.xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"x.docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"x.pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		"x.txt":  "",
	}
	for name, want := range cases {
		if got := documentMimeByExt(name); got != want {
			t.Errorf("documentMimeByExt(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSendWhatsAppAudioUsesPTTMessage(t *testing.T) {
	data := []byte("OggS-fake-opus")
	client := &fakeWhatsAppDocumentClient{uploadResult: whatsmeow.UploadResponse{URL: "https://media.example/audio", DirectPath: "/v/a", MediaKey: []byte{1}, FileEncSHA256: []byte{2}, FileSHA256: []byte{3}, FileLength: uint64(len(data))}}
	to, _ := types.ParseJID("77070000001@s.whatsapp.net")
	if err := sendWhatsAppAudio(context.Background(), client, to, data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(client.uploaded, data) || client.uploadType != whatsmeow.MediaAudio || client.sent.AudioMessage == nil {
		t.Fatalf("upload type=%q sent=%#v", client.uploadType, client.sent)
	}
	if !client.sent.AudioMessage.GetPTT() || client.sent.AudioMessage.GetMimetype() != "audio/ogg; codecs=opus" {
		t.Fatalf("audio message = %#v", client.sent.AudioMessage)
	}
}
