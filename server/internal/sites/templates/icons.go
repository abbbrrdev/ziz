package templates

import "html/template"

// icons are hand-drawn-looking line drawings (stroke = currentColor) used by program
// timelines and decorative spots. Paths are static constants, so template.HTML is safe.
var icons = map[string]string{
	"rings":    `<circle cx="17" cy="26" r="9"/><circle cx="29" cy="26" r="9"/><path d="M14 14l3-5 3 5M17 9v2"/>`,
	"glasses":  `<path d="M10 8h10l-1 9a4 4 0 0 1-8 0zM28 8h10l-1 9a4 4 0 0 1-8 0zM15 21v12M33 21v12M11 33h8M29 33h8M20 6l8-3"/>`,
	"dinner":   `<circle cx="24" cy="24" r="10"/><circle cx="24" cy="24" r="6"/><path d="M8 12v8a2 2 0 0 0 4 0v-8M10 20v18M38 12c-3 2-3 9 0 11v15"/>`,
	"cake":     `<path d="M10 38h28M12 38V28h24v10M15 28v-6h18v6M24 22v-5M24 13c-2 2 0 4 0 4s2-2 0-4zM12 32c3 2 5-2 8 0s5-2 8 0 5-2 8 0"/>`,
	"music":    `<path d="M18 34V12l16-4v22"/><circle cx="14" cy="34" r="4"/><circle cx="30" cy="30" r="4"/><path d="M18 18l16-4"/>`,
	"camera":   `<rect x="8" y="16" width="32" height="20" rx="3"/><circle cx="24" cy="26" r="6"/><path d="M18 16l2-4h8l2 4"/>`,
	"sparkle":  `<path d="M24 8v8M24 32v8M8 24h8M32 24h8M13 13l5 5M30 30l5 5M35 13l-5 5M18 30l-5 5"/>`,
	"heart":    `<path d="M24 37C13 29 8 23 8 17a7 7 0 0 1 16-3 7 7 0 0 1 16 3c0 6-5 12-16 20z"/>`,
	"pin":      `<path d="M24 41s12-12 12-21a12 12 0 0 0-24 0c0 9 12 21 12 21z"/><circle cx="24" cy="20" r="4"/>`,
	"envelope": `<rect x="7" y="13" width="34" height="23" rx="2"/><path d="M7 15l17 12 17-12"/>`,
	"dress":    `<path d="M20 8h8l-1 7 7 23H14l7-23z M20 8l-3-3M28 8l3-3"/>`,
	"gift":     `<rect x="9" y="19" width="30" height="19"/><path d="M7 13h34v6H7zM24 13v25M24 13c-4-7-11-5-8 0M24 13c4-7 11-5 8 0"/>`,
}

func icon(name string) template.HTML {
	p, ok := icons[name]
	if !ok {
		p = icons["heart"]
	}
	return template.HTML(`<svg class="ic" viewBox="0 0 48 48" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + p + `</svg>`)
}
