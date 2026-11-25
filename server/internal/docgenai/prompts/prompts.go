// Package prompts embeds internal/docgenai's model instructions (document
// content planning and per-unit filling, задача 30b) as markdown files —
// English.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
