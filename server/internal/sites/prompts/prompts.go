// Package prompts embeds internal/sites' model instructions (filling a
// mini-site's content) as markdown files — English.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
