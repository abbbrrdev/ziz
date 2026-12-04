package group

import "context"

type browserGroupKey struct{}

// WithBrowserGroup preserves the originating group through asynchronous work.
func WithBrowserGroup(ctx context.Context, groupID string) context.Context {
	return context.WithValue(ctx, browserGroupKey{}, groupID)
}

func BrowserGroup(ctx context.Context) string {
	id, _ := ctx.Value(browserGroupKey{}).(string)
	return id
}
