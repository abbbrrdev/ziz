package app

import (
	"context"
	"path/filepath"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mydata"
)

// Export builds a person-readable ZIP, sends it through their current
// channel, then offers a download URL that expires after 24 hours. Credentials
// are intentionally represented as connection status only.
func (m *myDataManager) Export(ctx context.Context, owner string) error {
	bundle, err := m.exportBundle(owner)
	if err != nil {
		return err
	}
	data, err := mydata.BuildZIP(bundle)
	if err != nil {
		return err
	}
	name := "ziz-my-data-" + m.now().Format("2006-01-02") + ".zip"
	token, err := m.a.exports.Put(owner, name, data)
	if err != nil {
		return err
	}
	if err := m.r.SendDocument(ctx, owner, name, data); err != nil {
		return err
	}
	return m.r.Send(ctx, owner, i18n.T(m.a.userLang(owner), "mydata.export_ready", m.a.web.URL("/my-data/"+token)))
}

func (m *myDataManager) exportBundle(owner string) (mydata.Bundle, error) {
	b := mydata.Bundle{Sections: map[string]any{}, Files: []mydata.File{}}
	user, reminders, known := m.a.store.Personal(owner)
	if known {
		b.Sections["profile"] = map[string]any{"user": user, "reminders": reminders}
	}
	if m.a.memory != nil {
		memory, err := m.a.memory.Export(owner)
		if err != nil {
			return b, err
		}
		b.Sections["memory"] = memory
	}
	if err := m.exportDocuments(owner, &b); err != nil {
		return b, err
	}
	if err := m.exportSites(owner, &b); err != nil {
		return b, err
	}
	m.exportSimpleStores(owner, &b)
	return b, nil
}

func (m *myDataManager) exportDocuments(owner string, b *mydata.Bundle) error {
	if m.a.docStore == nil {
		return nil
	}
	docs, err := m.a.docStore.Export(owner)
	if err != nil {
		return err
	}
	meta := make([]any, 0, len(docs))
	for _, doc := range docs {
		meta = append(meta, map[string]any{"document": doc.Doc, "spec": doc.Spec})
		b.Files = append(b.Files, mydata.File{Name: filepath.Join("documents", doc.Doc.ID, filepath.Base(doc.Doc.Filename)), Data: doc.Data})
	}
	b.Sections["documents"] = meta
	return nil
}

func (m *myDataManager) exportSites(owner string, b *mydata.Bundle) error {
	if m.a.sites == nil {
		return nil
	}
	sites, err := m.a.sites.Export(owner)
	if err != nil {
		return err
	}
	meta := make([]any, 0, len(sites))
	for _, site := range sites {
		meta = append(meta, map[string]any{"site": site.Site, "rsvps": site.RSVPs})
		for name, data := range site.Media {
			b.Files = append(b.Files, mydata.File{Name: filepath.Join("sites", site.Site.Slug, "media", filepath.Base(name)), Data: data})
		}
	}
	b.Sections["sites"] = meta
	return nil
}

func (m *myDataManager) exportSimpleStores(owner string, b *mydata.Bundle) {
	if m.a.calendar != nil && m.a.calendar.Local != nil {
		b.Sections["calendar"] = m.a.calendar.Local.Export(owner)
	}
	if m.a.google != nil && m.a.google.Connected(owner) {
		b.Sections["google"] = map[string]any{"connected": true, "services": m.connectedServices(owner)}
	}
	if m.a.connectors != nil {
		b.Sections["connectors"] = m.a.connectors.List(owner) // List masks tokens.
	}
	if m.a.tasks != nil {
		b.Sections["tasks"] = m.a.tasks.All(owner)
	}
	if m.a.recipes != nil {
		b.Sections["recipes"] = m.a.recipes.List(owner)
	}
	if m.a.watches != nil {
		b.Sections["watchers"] = m.a.watches.All(owner)
	}
	if m.a.people != nil {
		b.Sections["people"] = m.a.people.List(owner)
	}
	if m.a.govDocs != nil {
		b.Sections["government_documents"] = m.a.govDocs.List(owner)
	}
	if m.a.platonus != nil {
		if c, ok := m.a.platonus.store.Status(owner); ok {
			b.Sections["platonus"] = c // Status never includes the password
		}
	}
	if m.a.helpers != nil {
		b.Sections["helpers"] = m.a.helpers.List(owner)
	}
	if m.a.elders != nil {
		b.Sections["elder_relations"] = m.a.elders.List(owner)
	}
	if m.a.rfqs != nil {
		b.Sections["requests_for_proposals"] = m.a.rfqs.All(owner)
	}
	if m.a.tickets != nil {
		b.Sections["tickets"] = m.a.tickets.All(owner)
	}
	if m.a.outreach != nil {
		b.Sections["outreach"] = m.a.outreach.All(owner)
	}
	if m.a.codeTasks != nil {
		b.Sections["code_tasks"] = m.a.codeTasks.All(owner)
	}
	if m.a.devices != nil {
		b.Sections["desktop_devices"] = m.a.devices.For(owner)
	}
	if m.a.statements != nil {
		b.Sections["subscriptions"] = m.a.statements.store.List(owner)
	}
	if m.a.groupHistory != nil {
		if rows, err := m.a.groupHistory.EntriesForAuthor(owner); err == nil {
			b.Sections["group_history"] = rows
		}
	}
	if m.a.usage != nil {
		if rows, err := m.a.usage.EventsForUser(owner); err == nil {
			b.Sections["usage"] = rows
		}
	}
	m.exportBusiness(owner, b)
	b.Sections["export"] = map[string]any{
		"created_at": m.now().UTC(),
		"notice":     "OAuth tokens, API keys, download tokens and browser profiles are excluded from this archive.",
	}
}

func (m *myDataManager) exportBusiness(owner string, b *mydata.Bundle) {
	if m.a.business == nil {
		return
	}
	id, err := telegramOwnerID(owner)
	if err != nil {
		return
	}
	b.Sections["telegram_business"] = m.a.business.store.ExportOwner(id)
}
