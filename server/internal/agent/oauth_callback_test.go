package agent

import (
	"context"
	"errors"

	"github.com/rauan/ziz/internal/google"
)

func testAgentGoogleCallback(s *google.Service, ctx context.Context, code, state string) (string, []string, error) {
	_, binding, ok := s.BeginAuthorization(state)
	if !ok {
		return "", nil, errors.New("test OAuth link unavailable")
	}
	return s.Callback(ctx, code, state, binding)
}
