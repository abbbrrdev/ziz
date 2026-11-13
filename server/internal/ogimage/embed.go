package ogimage

import "embed"

//go:embed assets/google.png assets/github.png assets/mcp.png assets/bank.png
var assets embed.FS

// Asset returns the pre-generated PNG bytes for provider ("google", "github",
// "mcp" or "bank"). Regenerate with:
//
//	cd internal/ogimage/gen && npm install && npm run generate
func Asset(provider string) ([]byte, bool) {
	b, err := assets.ReadFile("assets/" + provider + ".png")
	if err != nil {
		return nil, false
	}
	return b, true
}
