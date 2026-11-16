package imessage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SendAudio delivers an Ogg/Opus file through Messages' attachment mechanism.
func (b *Bridge) SendAudio(ctx context.Context, to, filename string, data []byte) error {
	if len(data) == 0 || len(data) > 12<<20 {
		return errors.New("invalid iMessage audio size")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "voice.ogg"
	}
	dir, err := os.MkdirTemp("", "ziz-imessage-audio-*")
	if err != nil {
		return fmt.Errorf("create temporary iMessage audio dir: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, filepath.Base(filename))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write temporary iMessage audio: %w", err)
	}
	return b.SendFile(ctx, to, path)
}
