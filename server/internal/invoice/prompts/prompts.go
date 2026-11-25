// Package prompts embeds internal/invoice's model instructions as markdown
// files — English.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
