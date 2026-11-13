package sites

import (
	"context"
	"errors"
	"time"
)

const siteFillTimeout = 45 * time.Second

// ErrFillTimeout is safe to show in a chat: no provider or input details leak.
var ErrFillTimeout = errors.New("не успел собрать сайт за 45 секунд; попробуй ещё раз, пожалуйста")

func fillError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrFillTimeout
	}
	return err
}
