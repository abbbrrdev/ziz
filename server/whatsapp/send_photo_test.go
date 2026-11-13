package main

import (
	"bytes"
	"context"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

type fakeWhatsAppPhotoClient struct {
	uploaded     []byte
	uploadType   whatsmeow.MediaType
	sentTo       types.JID
	sent         *waE2E.Message
	uploadResult whatsmeow.UploadResponse
}

func (f *fakeWhatsAppPhotoClient) Upload(_ context.Context, image []byte, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	f.uploaded = append([]byte(nil), image...)
	f.uploadType = kind
	return f.uploadResult, nil
}

func (f *fakeWhatsAppPhotoClient) SendMessage(_ context.Context, to types.JID, message *waE2E.Message, _ ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	f.sentTo, f.sent = to, message
	return whatsmeow.SendResponse{}, nil
}

func TestSendWhatsAppPhotoUsesUploadAndImageMessage(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00")
	client := &fakeWhatsAppPhotoClient{uploadResult: whatsmeow.UploadResponse{
		URL: "https://media.example/image", DirectPath: "/v/t/image", MediaKey: []byte{1},
		FileEncSHA256: []byte{2}, FileSHA256: []byte{3}, FileLength: uint64(len(image)),
	}}
	to, err := types.ParseJID("77070000001@s.whatsapp.net")
	if err != nil {
		t.Fatal(err)
	}
	if err := sendWhatsAppPhoto(context.Background(), client, to, image, "QR-код вашего сайта"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(client.uploaded, image) || client.uploadType != whatsmeow.MediaImage {
		t.Fatalf("upload = %q, %q", client.uploaded, client.uploadType)
	}
	if client.sentTo != to || client.sent == nil || client.sent.ImageMessage == nil {
		t.Fatalf("sent message = %#v to %s", client.sent, client.sentTo)
	}
	photo := client.sent.ImageMessage
	if photo.GetMimetype() != "image/png" || photo.GetCaption() != "QR-код вашего сайта" {
		t.Fatalf("image message = %#v", photo)
	}
	if photo.GetURL() != client.uploadResult.URL || photo.GetDirectPath() != client.uploadResult.DirectPath || !bytes.Equal(photo.GetMediaKey(), client.uploadResult.MediaKey) {
		t.Fatalf("upload metadata was not copied: %#v", photo)
	}
}
