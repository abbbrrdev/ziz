package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/rauan/ziz/internal/render"
)

// whatsappPhotoClient is deliberately the two-operation seam needed to send
// a photo. It keeps the wire implementation testable without a live WhatsApp
// account or a network connection.
type whatsappPhotoClient interface {
	Upload(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	SendMessage(context.Context, types.JID, *waE2E.Message, ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
}

func (c *channel) SendPhoto(ctx context.Context, to string, image []byte, caption string) error {
	cli, chat, err := c.jid(to)
	if err != nil {
		return err
	}
	return sendWhatsAppPhoto(ctx, cli, chat, image, caption)
}

func sendWhatsAppPhoto(ctx context.Context, cli whatsappPhotoClient, chat types.JID, image []byte, caption string) error {
	if len(image) == 0 {
		return errors.New("пустое изображение")
	}
	mime := http.DetectContentType(image)
	if mime != "image/jpeg" && mime != "image/png" {
		return errors.New("WhatsApp поддерживает для отправки только JPEG и PNG")
	}
	media, err := cli.Upload(ctx, image, whatsmeow.MediaImage)
	if err != nil {
		return fmt.Errorf("загрузить изображение в WhatsApp: %w", err)
	}
	_, err = cli.SendMessage(ctx, chat, &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		Caption:       proto.String(render.WhatsApp(caption)),
		Mimetype:      proto.String(mime),
		URL:           &media.URL,
		DirectPath:    &media.DirectPath,
		MediaKey:      media.MediaKey,
		FileEncSHA256: media.FileEncSHA256,
		FileSHA256:    media.FileSHA256,
		FileLength:    &media.FileLength,
	}})
	if err != nil {
		return fmt.Errorf("отправить изображение в WhatsApp: %w", err)
	}
	return nil
}
