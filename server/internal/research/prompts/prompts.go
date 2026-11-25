// Package prompts embeds internal/research's model instructions (plan,
// per-subquestion answer, final summary) as markdown files — English.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
