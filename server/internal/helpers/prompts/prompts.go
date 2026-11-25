// Package prompts embeds internal/helpers' model instructions (the meal
// photo classifier) as markdown files — English.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
