package sites

import "github.com/rauan/ziz/internal/sites/templates"

// Split out of store.go (задача 50) to keep that file within the repo's
// 500-line limit — see CLAUDE.md "Новая функциональность — отдельный файл".
// These are pure deep-copy helpers for Store's in-memory snapshots; they own
// no state of their own.

func cloneDisk(in disk) disk {
	out := disk{Sites: make([]Site, len(in.Sites)), RSVPs: make(map[string][]RSVP, len(in.RSVPs))}
	for i, site := range in.Sites {
		out.Sites[i] = cloneSite(site)
	}
	for slug, replies := range in.RSVPs {
		out.RSVPs[slug] = append([]RSVP(nil), replies...)
	}
	out.EditGrants = make(map[string]map[string]rsvpEditGrant, len(in.EditGrants))
	for slug, grants := range in.EditGrants {
		out.EditGrants[slug] = make(map[string]rsvpEditGrant, len(grants))
		for id, grant := range grants {
			out.EditGrants[slug][id] = grant
		}
	}
	return out
}

func cloneSite(v Site) Site { v.Content = cloneContent(v.Content); return v }

func cloneContent(in templates.SiteContent) templates.SiteContent {
	out := in
	out.DressColors = append([]string(nil), in.DressColors...)
	out.Program = append([]templates.ProgramItem(nil), in.Program...)
	out.Notes = append([]templates.Note(nil), in.Notes...)
	out.Photos = append([]templates.Photo(nil), in.Photos...)
	out.Socials = append([]string(nil), in.Socials...)
	out.MenuSections = make([]templates.MenuSection, len(in.MenuSections))
	for i, section := range in.MenuSections {
		out.MenuSections[i] = section
		out.MenuSections[i].Items = append([]templates.MenuItem(nil), section.Items...)
	}
	if in.Map != nil {
		m := *in.Map
		out.Map = &m
	}
	return out
}
