package sites

import "context"

type langKey struct{}

func withLang(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, langKey{}, lang)
}

// LangFrom reports the language detected for the request that produced ctx
// (site_create's own text), or "ru" if none was attached. DetectLang
// (internal/i18n), progressCollecting/progressTimeout/QRCaption/
// InviteLinkMeta (internal/i18n.T with the "sites.*" keys) used to live
// here too, each with its own ru/kk/en switch — merged into the shared
// catalog (docs/tasks/52-i18n.md §1.8/§4) so this package and
// internal/app's capture/router glue don't carry a second i18n mechanism.
func LangFrom(ctx context.Context) string {
	if l, ok := ctx.Value(langKey{}).(string); ok && l != "" {
		return l
	}
	return "ru"
}
