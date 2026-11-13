// Package ogimage serves the 1200×630 link-preview images chat apps show for
// Ziz's OAuth start pages (internal/app/google.go, connector.go): a light
// card with the provider's real icon and a small Ziz mark in the corner, the
// same idea as Folk's preview cards. The PNGs themselves are pre-rendered by
// internal/ogimage/gen (Node + Playwright, not part of this build) from the
// SVGs in internal/ogimage/src — this package only embeds and serves them.
package ogimage

const (
	Width  = 1200
	Height = 630
)
