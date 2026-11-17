// Package redact strips known secret values out of error messages before
// they reach a log line or a tool result a model might relay to a person.
//
// The concrete bug this exists for: Go's net/http wraps every transport
// failure (timeout, DNS, connection refused, TLS) in a *url.Error whose
// Error() method embeds the full request URL verbatim. Telegram's Bot API
// and 2GIS's Catalog API both put the secret directly in that URL (as
// ".../bot<TOKEN>/..." or "?key=<KEY>"), so a plain network error for
// those clients leaks the secret into "err", "err", err)-style log lines
// exactly the way a successful, non-secret-bearing request never would.
// Header-based Authorization secrets (Bearer tokens, OAuth access tokens)
// are not embedded in *url.Error today, but every HTTP client here still
// redacts its secret before returning an error — defense in depth against
// a future debug dump, retry wrapper, or stdlib change that does include it.
package redact

import (
	"errors"
	"strings"
)

// mask replaces a secret of any length with a fixed-width marker. A
// fixed-width output (rather than, say, a length-preserving one) avoids
// leaking the secret's length as a side channel.
const mask = "***"

// Secret returns err with every occurrence of each non-empty secret
// replaced by "***". It returns err unchanged (same value, so errors.As/Is
// against the original type still works) when none of the secrets
// actually appear in its message — the common case for ordinary API
// errors, which never echo the credential back.
func Secret(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	out := msg
	for _, s := range secrets {
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, mask)
	}
	if out == msg {
		return err
	}
	return errors.New(out)
}
