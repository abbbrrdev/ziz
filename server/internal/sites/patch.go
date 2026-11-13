package sites

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/rauan/ziz/internal/sites/templates"
)

// contentPatchDTO deliberately uses pointers: omitted fields are different
// from empty fields. This is the model schema used exclusively by site_update.
type contentPatchDTO struct {
	Style       *string                  `json:"style"`
	Theme       *string                  `json:"theme"`
	Mode        *string                  `json:"mode"`
	Lang        *string                  `json:"lang"`
	Title       *string                  `json:"title"`
	Occasion    *string                  `json:"occasion"`
	Date        *string                  `json:"date"`
	DateISO     *string                  `json:"date_iso"`
	Time        *string                  `json:"time"`
	Venue       *string                  `json:"venue"`
	Address     *string                  `json:"address"`
	Map         *templates.Coordinates   `json:"map"`
	DressCode   *string                  `json:"dress_code"`
	DressColors *[]string                `json:"dress_colors"`
	Story       *string                  `json:"story"`
	Program     *[]templates.ProgramItem `json:"program"`
	Notes       *[]templates.Note        `json:"notes"`
	RSVP        *bool                    `json:"rsvp"`
	Photos      *[]templates.Photo       `json:"photos"`
	Role        *string                  `json:"role"`
	Phone       *string                  `json:"phone"`
	Socials     *[]string                `json:"socials"`
	Menu        *[]templates.MenuSection `json:"menu_sections"`
}

func contentPatchFromJSON(raw []byte, previous templates.SiteContent, fallback templates.Kind) (templates.SiteContent, bool) {
	var patch contentPatchDTO
	if err := json.Unmarshal(raw, &patch); err != nil {
		return previous, false
	}
	c := previous
	if patch.Style != nil {
		c.Style = *patch.Style
	}
	if patch.Theme != nil {
		c.Theme = *patch.Theme
	}
	if patch.Mode != nil {
		c.Mode = templates.Mode(*patch.Mode)
	}
	if patch.Lang != nil {
		c.Lang = templates.Lang(*patch.Lang)
	}
	if patch.Title != nil {
		c.Title = *patch.Title
	}
	if patch.Occasion != nil {
		c.Occasion = *patch.Occasion
	}
	if patch.Date != nil {
		c.Date = *patch.Date
	}
	if patch.DateISO != nil {
		c.DateISO = *patch.DateISO
	}
	if patch.Time != nil {
		c.Time = *patch.Time
	}
	if patch.Venue != nil {
		c.Venue = *patch.Venue
	}
	if patch.Address != nil {
		c.Address = *patch.Address
	}
	if patch.Map != nil {
		m := *patch.Map
		c.Map = &m
	}
	if patch.DressCode != nil {
		c.DressCode = *patch.DressCode
	}
	if patch.DressColors != nil {
		c.DressColors = *patch.DressColors
	}
	if patch.Story != nil {
		c.Story = *patch.Story
	}
	if patch.Program != nil {
		c.Program = *patch.Program
	}
	if patch.Notes != nil {
		c.Notes = *patch.Notes
	}
	if patch.RSVP != nil {
		c.RSVP = *patch.RSVP
	}
	if patch.Photos != nil {
		c.Photos = *patch.Photos
	}
	if patch.Role != nil {
		c.Role = *patch.Role
	}
	if patch.Phone != nil {
		c.Phone = *patch.Phone
	}
	if patch.Socials != nil {
		c.Socials = *patch.Socials
	}
	if patch.Menu != nil {
		c.MenuSections = *patch.Menu
	}
	return normalizeContent(c, fallback), true
}

func siteContentPatchSchema() json.RawMessage {
	// All fields are optional by design. A model which only changes a theme
	// therefore cannot erase an event's date or address.
	return json.RawMessage(`{"type":"object","properties":{"style":{"type":"string"},"theme":{"type":"string"},"mode":{"type":"string","enum":["","light","dark"]},"lang":{"type":"string","enum":["ru","kk","both"]},"title":{"type":"string"},"occasion":{"type":"string"},"date":{"type":"string"},"date_iso":{"type":"string"},"time":{"type":"string"},"venue":{"type":"string"},"address":{"type":"string"},"map":{"type":"object","properties":{"lat":{"type":"number"},"lon":{"type":"number"}}},"dress_code":{"type":"string"},"dress_colors":{"type":"array","items":{"type":"string"}},"story":{"type":"string"},"rsvp":{"type":"boolean"},"role":{"type":"string"},"phone":{"type":"string"},"socials":{"type":"array","items":{"type":"string"}},"photos":{"type":"array","items":{"type":"object","properties":{"url":{"type":"string"},"alt":{"type":"string"}}}},"program":{"type":"array","items":{"type":"object","properties":{"time":{"type":"string"},"title":{"type":"string"}}}},"notes":{"type":"array","items":{"type":"object","properties":{"title":{"type":"string"},"text":{"type":"string"}}}},"menu_sections":{"type":"array","items":{"type":"object"}}}}`)
}

// preventInventedPatch independently protects the human-supplied facts which
// could cause somebody to travel or call. Cosmetic and prose changes remain
// freely editable. If a protected value was invented, leave it unchanged and
// expose a concise question to the conversation model.
func preventInventedPatch(c, previous templates.SiteContent, source string) (templates.SiteContent, []string) {
	var rejected []string
	protect := func(name, next, old string, undo func()) {
		if next != old && strings.TrimSpace(next) != "" && !sourceContains(source, next) {
			undo()
			rejected = append(rejected, name)
		}
	}
	protect("дату", c.Date, previous.Date, func() { c.Date = previous.Date; c.DateISO = previous.DateISO })
	protect("дату", c.DateISO, previous.DateISO, func() { c.Date = previous.Date; c.DateISO = previous.DateISO })
	protect("время", c.Time, previous.Time, func() { c.Time = previous.Time })
	protect("место", c.Venue, previous.Venue, func() { c.Venue = previous.Venue })
	protect("адрес", c.Address, previous.Address, func() { c.Address = previous.Address; c.Map = previous.Map })
	protect("телефон", c.Phone, previous.Phone, func() { c.Phone = previous.Phone })
	return c, uniqueStrings(rejected)
}

func sourceContains(source, value string) bool {
	value = normalizedWords(value)
	return value != "" && strings.Contains(normalizedWords(source), value)
}

func normalizedWords(in string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(in) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func uniqueStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, value := range in {
		if !contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}
