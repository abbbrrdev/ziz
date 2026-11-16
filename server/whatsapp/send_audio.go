package main

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

type whatsappAudioClient interface {
	Upload(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	SendMessage(context.Context, types.JID, *waE2E.Message, ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
}

// SendAudio delivers Ogg/Opus as a WhatsApp push-to-talk voice note.
func (c *channel) SendAudio(ctx context.Context, to string, data []byte) error {
	cli, chat, err := c.jid(to)
	if err != nil {
		return err
	}
	return sendWhatsAppAudio(ctx, cli, chat, data)
}

func sendWhatsAppAudio(ctx context.Context, cli whatsappAudioClient, chat types.JID, data []byte) error {
	if len(data) == 0 {
		return errors.New("пустое аудио")
	}
	media, err := cli.Upload(ctx, data, whatsmeow.MediaAudio)
	if err != nil {
		return fmt.Errorf("загрузить аудио в WhatsApp: %w", err)
	}
	_, err = cli.SendMessage(ctx, chat, &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		URL: &media.URL, DirectPath: &media.DirectPath, MediaKey: media.MediaKey,
		FileEncSHA256: media.FileEncSHA256, FileSHA256: media.FileSHA256, FileLength: &media.FileLength,
		Mimetype: proto.String("audio/ogg; codecs=opus"), PTT: proto.Bool(true),
	}})
	if err != nil {
		return fmt.Errorf("отправить голосовое в WhatsApp: %w", err)
	}
	return nil
}
