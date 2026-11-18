package agent

import "context"

type toolLogKey struct{}

// WithToolLog attaches a slice a caller can read back after Handle returns
// to see which tools ran during that turn (задача "desktop ux round 3"
// п.1г — "desktop: content" logs which tools were used to prepare text).
// Kept out of Handle's own return shape so ordinary chat callers are
// unaffected; a caller that never attaches one just gets no record.
func WithToolLog(ctx context.Context, names *[]string) context.Context {
	return context.WithValue(ctx, toolLogKey{}, names)
}

func toolLogFrom(ctx context.Context) *[]string {
	names, _ := ctx.Value(toolLogKey{}).(*[]string)
	return names
}
