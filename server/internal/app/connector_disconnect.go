package app

import (
	"context"
	"errors"

	"github.com/rauan/ziz/internal/connector"
)

// disconnectConnector uses the current generation and provider for both chat
// requests and privacy deletion; disabled records remain visible for retry.
func (a *app) disconnectConnector(ctx context.Context, owner, name string) error {
	if a.connectors == nil {
		return errors.New("connector storage unavailable")
	}
	generation, err := a.connectors.Generation(owner, name)
	if err != nil {
		return err
	}
	var current connector.Connector
	found := false
	for _, item := range a.connectors.List(owner) {
		if item.Name == name && item.Generation == generation {
			current, found = item, true
			break
		}
	}
	if !found {
		return connector.ErrStaleGeneration
	}
	oauth := a.connectorOAuth
	if current.OAuthGitHub && a.githubOAuth != nil {
		oauth = a.githubOAuth
	}
	if oauth == nil {
		return errors.New("provider revocation unavailable")
	}
	return oauth.RevokeGeneration(ctx, owner, name, generation)
}

// disconnectOwnerConnectors preserves failed grants encrypted and disabled so
// the deletion reports incomplete and the owner can retry provider revocation.
func (a *app) disconnectOwnerConnectors(ctx context.Context, owner string) (int, error) {
	if a.connectors == nil {
		return 0, nil
	}
	rows := a.connectors.List(owner)
	removed := 0
	var errs []error
	for _, row := range rows {
		if err := a.disconnectConnector(ctx, owner, row.Name); err != nil {
			errs = append(errs, err)
		} else {
			removed++
		}
	}
	return removed, errors.Join(errs...)
}
