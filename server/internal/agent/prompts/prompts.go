// Package prompts embeds Ziz's system-prompt modules as markdown files, so
// internal/agent's Go source stays free of large text blobs. English is the
// working language for every rule; example replies to a person or a
// business stay in Russian, marked "example tone" — see
// docs/architecture/agent.md for the module list, gating rules and the
// migration table from the old single persona.go string.
package prompts

import "embed"

//go:embed *.md
var Files embed.FS
