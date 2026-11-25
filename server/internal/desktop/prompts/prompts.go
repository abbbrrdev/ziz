// Package prompts embeds internal/desktop's model instructions as markdown
// files — English; example replies stay in Russian, marked "example tone".
// See docs/architecture/desktop.md.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
