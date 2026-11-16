package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// whatsappDocumentClient mirrors whatsappPhotoClient's seam (see
// send_photo.go) for the document upload/send pair, kept testable without a
// live WhatsApp account.
type whatsappDocumentClient interface {
	Upload(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	SendMessage(context.Context, types.JID, *waE2E.Message, ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
}

// SendDocument delivers an arbitrary file (задача 30's generated
// .xlsx/.docx/.pptx) with its real filename and the matching Office MIME
// type, so WhatsApp shows and re-downloads it correctly.
func (c *channel) SendDocument(ctx context.Context, to, filename string, data []byte) error {
	cli, chat, err := c.jid(to)
	if err != nil {
		return err
	}
	return sendWhatsAppDocument(ctx, cli, chat, filename, data)
}

func sendWhatsAppDocument(ctx context.Context, cli whatsappDocumentClient, chat types.JID, filename string, data []byte) error {
	if len(data) == 0 {
		return errors.New("пустой файл документа")
	}
	mime := documentMimeByExt(filename)
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	media, err := cli.Upload(ctx, data, whatsmeow.MediaDocument)
	if err != nil {
		return fmt.Errorf("загрузить документ в WhatsApp: %w", err)
	}
	_, err = cli.SendMessage(ctx, chat, &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		FileName:      proto.String(filename),
		Mimetype:      proto.String(mime),
		URL:           &media.URL,
		DirectPath:    &media.DirectPath,
		MediaKey:      media.MediaKey,
		FileEncSHA256: media.FileEncSHA256,
		FileSHA256:    media.FileSHA256,
		FileLength:    &media.FileLength,
	}})
	if err != nil {
		return fmt.Errorf("отправить документ в WhatsApp: %w", err)
	}
	return nil
}

// documentMimeByExt covers the three задача 30 kinds explicitly: Go's
// http.DetectContentType only sees "it's a zip" for all of them, which
// WhatsApp would show as a generic file rather than the right app icon.
func documentMimeByExt(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	default:
		return ""
	}
}
