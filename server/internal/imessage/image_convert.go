package imessage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const maxImageAttachmentBytes = 12 << 20

// readIncomingImage converts the two HEIF variants iPhones commonly attach
// before the relay serializes the message. Other images stay in memory and
// keep their original bytes. The short-lived JPEG file is removed before the
// message leaves this Mac.
func (b *Bridge) readIncomingImage(ctx context.Context, raw, mime string) ([]byte, string, error) {
	path, err := imageAttachmentPath(raw)
	if err != nil {
		return nil, "", errors.New("не удалось открыть вложение")
	}
	if isHEIC(mime, path) {
		image, err := b.convertHEIC(ctx, path)
		if err != nil {
			return nil, "", err
		}
		return image, "image/jpeg", nil
	}
	image, err := readImageAttachment(raw)
	if err != nil {
		return nil, "", errors.New("не удалось прочитать вложение")
	}
	return image, imageMIME(mime, path), nil
}

func isHEIC(mime, path string) bool {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if mime == "image/heic" || mime == "image/heif" {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".heic", ".heif":
		return true
	default:
		return false
	}
}

func (b *Bridge) convertHEIC(ctx context.Context, source string) ([]byte, error) {
	tmp, err := os.CreateTemp("", "ziz-imessage-heic-*.jpg")
	if err != nil {
		return nil, errors.New("не удалось подготовить JPEG")
	}
	target := tmp.Name()
	if err := tmp.Close(); err != nil {
		os.Remove(target)
		return nil, errors.New("не удалось подготовить JPEG")
	}
	defer os.Remove(target)

	conversionCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := b.runSIPS(conversionCtx, "-s", "format", "jpeg", source, "--out", target); err != nil {
		return nil, fmt.Errorf("не удалось преобразовать HEIC в JPEG: %w", err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Size() == 0 || info.Size() > maxImageAttachmentBytes {
		return nil, errors.New("преобразованный JPEG слишком большой или недоступен")
	}
	image, err := os.ReadFile(target)
	if err != nil {
		return nil, errors.New("не удалось прочитать преобразованный JPEG")
	}
	return image, nil
}

func (b *Bridge) runSIPS(ctx context.Context, args ...string) error {
	if b.runImageCommand != nil {
		return b.runImageCommand(ctx, "sips", args...)
	}
	if err := exec.CommandContext(ctx, "sips", args...).Run(); err != nil {
		return errors.New("sips не смог преобразовать фото")
	}
	return nil
}
