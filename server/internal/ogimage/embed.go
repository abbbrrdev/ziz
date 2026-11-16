package ogimage

import "embed"

//go:embed assets/google.png assets/github.png assets/mcp.png assets/bank.png assets/helper-meal.png assets/helper-gym.png assets/helper-focus.png assets/helper-custom.png assets/doc-xlsx.png assets/doc-docx.png assets/doc-pptx.png
var assets embed.FS

// Asset returns the pre-generated PNG bytes for provider ("google", "github",
// "mcp", "bank" or one of the mini-helper kinds "helper-meal"/"helper-gym"/
// "helper-focus"/"helper-custom" or "doc-xlsx"/"doc-docx"/"doc-pptx"). Regenerate with:
//
//	cd internal/ogimage/gen && npm install && npm run generate
func Asset(provider string) ([]byte, bool) {
	b, err := assets.ReadFile("assets/" + provider + ".png")
	if err != nil {
		return nil, false
	}
	return b, true
}
