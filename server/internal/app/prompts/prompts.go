// Package prompts embeds internal/app's own model instructions (document
// generation from a template, задача 46) as markdown files — English.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
