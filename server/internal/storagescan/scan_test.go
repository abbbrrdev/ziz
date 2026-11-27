package storagescan_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/codeagent"
	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/gov"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/heroes"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/mydata"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/people"
	"github.com/rauan/ziz/internal/photoedit"
	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/rfq"
	"github.com/rauan/ziz/internal/shortlink"
	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/sites/templates"
	"github.com/rauan/ziz/internal/statements"
	"github.com/rauan/ziz/internal/sticker"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/ticket"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/watch"
)

type fakeSender struct{}

func (fakeSender) Send(context.Context, string, string) error { return nil }

func TestPersonalStoresDoNotExposeMarkers(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{42}, 32)
	now := time.Now().UTC()
	const marker = "ZIZ_PRIVATE_MARKER_729e1046"
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(dir, key)
	check(err)
	_, err = st.AddReminder("owner", now, marker)
	check(err)
	tasks, err := task.Open(dir, key)
	check(err)
	_, err = tasks.Create("owner", marker, nil, now.Add(time.Hour))
	check(err)
	cal, err := calendar.OpenStore(dir, key)
	check(err)
	_, err = cal.Create("owner", calendar.Event{Title: marker, Start: now, End: now.Add(time.Hour)})
	check(err)
	groups, err := group.Open(dir, key)
	check(err)
	_, err = groups.Create("group", "tg", "native", marker, []string{"yes", "no"}, false, now)
	check(err)
	admissions, err := onboarding.Open(dir, key)
	check(err)
	_, err = admissions.Legacy(marker, "v1", now)
	check(err)
	_, _, err = admissions.JoinWaitlist("tg", "waiter", marker, "", now)
	check(err)
	persons, err := people.Open(dir, key)
	check(err)
	_, err = persons.Upsert(people.Person{Owner: "owner", Name: marker})
	check(err)
	elders, err := elder.Open(dir, key)
	check(err)
	_, err = elders.Add(elder.Elder{Phone: "+77010000000", Name: marker, Helpers: []elder.Helper{{Handle: "owner"}}})
	check(err)
	com, err := communities.Open(dir, key, []string{"games"}, 3)
	check(err)
	_, err = com.Create("owner", "group", "games", "Astana", marker, "", "", false)
	check(err)
	games, err := boardgames.Open(dir, key)
	check(err)
	_, err = games.Create("owner", marker, []boardgames.Option{{Label: "game", DateISO: now.Add(48 * time.Hour).Format(time.DateOnly)}}, time.UTC, now)
	check(err)
	pendingStore, err := pending.Open(dir, key)
	check(err)
	_, _, err = pendingStore.Create("owner", "kind", "task", json.RawMessage(`{}`), marker)
	check(err)
	actions, err := action.Open(dir, key)
	check(err)
	_, _, err = actions.CreateBatch("owner", "group", "author", "signature", "kind", marker, []string{"yes"}, []string{"payload"})
	check(err)
	subs, err := statements.Open(dir, key)
	check(err)
	check(subs.Remember("owner", []statements.Subscription{{Name: marker}}))
	biz, err := business.Open(dir, 30, key)
	check(err)
	check(biz.PutMessage(business.Message{ID: 1, ConnectionID: "connection", ChatID: 1, Text: marker}))
	mem, err := memory.Open(dir, key, 30, nil)
	check(err)
	check(mem.Remember("owner", marker, "test", now))

	history, err := grouphistory.Open(dir, key, 24)
	check(err)
	_, err = history.Enable("group")
	check(err)
	_, err = history.Append("group", grouphistory.Entry{At: now, AuthorID: "author", Text: marker})
	check(err)
	hs, err := helpers.Open(dir, key)
	check(err)
	_, err = hs.Create(helpers.Helper{Owner: "owner", Kind: helpers.Custom, Name: marker}, 5)
	check(err)
	recipes, err := recipe.Open(dir, 5, key)
	check(err)
	_, err = recipes.Create(recipe.Recipe{Owner: "owner", Title: marker, Instruction: "test", Trigger: recipe.Trigger{Kind: "schedule", Every: "daily"}})
	check(err)
	siteStore, err := sites.Open(dir, key)
	check(err)
	site, err := siteStore.Create("owner", templates.SiteContent{Title: marker})
	check(err)
	check(siteStore.WritePhoto(site.ID, "photo_12345678", []byte(marker)))
	watches, err := watch.Open(dir, key)
	check(err)
	_, err = watches.Create(watch.Watch{Owner: "owner", Query: marker, URL: "https://example.com", Source: "feed"})
	check(err)

	docs, err := docstore.Open(dir, key)
	check(err)
	_, _, err = docs.Create("owner", marker, docgen.Spec{Kind: docgen.Docx, Docx: &docgen.DocxSpec{Blocks: []docgen.Block{{Type: docgen.BlockParagraph, Text: marker}}}})
	check(err)
	government, err := gov.Open(dir, key)
	check(err)
	_, err = government.Add(gov.Document{Owner: marker, Kind: gov.KindPassport, ExpiresOn: now.Add(24 * time.Hour)})
	check(err)
	contact, err := outreach.Open(dir, fakeSender{}, outreach.ModeTest, "+77010000001", time.Hour, key)
	check(err)
	_, err = contact.Start(context.Background(), "owner", marker, "+77010000002", "test", marker)
	check(err)

	code, err := codeagent.OpenStore(dir, key)
	check(err)
	_, err = code.Create(codeagent.Row{Owner: "owner", Task: marker})
	check(err)
	hero, err := heroes.OpenStore(dir, key)
	check(err)
	_, err = hero.Create("owner", heroes.Hero{Name: marker, Visibility: "me"})
	check(err)
	requests, err := rfq.Open(dir, key)
	check(err)
	_, err = requests.Create("owner", rfq.Brief{Date: "2030-01-01", Time: "12:00", People: 2, Wishes: marker}, []rfq.Venue{{Name: "one"}, {Name: "two"}}, now.Add(time.Hour), "task")
	check(err)
	tickets, err := ticket.Open(dir, key)
	check(err)
	_, err = tickets.Create(ticket.Ticket{Owner: "owner", Summary: marker})
	check(err)
	links, err := shortlink.Open(dir, key)
	check(err)
	_, err = links.Create("https://2gis.kz/" + marker)
	check(err)
	auth, err := mobileapi.OpenAuthStore(dir, key)
	check(err)
	_, err = auth.IssueToken(marker)
	check(err)
	push, err := mobileapi.OpenPushStore(dir, key)
	check(err)
	check(push.Register(marker, "token", "ios"))
	names, err := mobileapi.OpenUsernameStore(dir, key)
	check(err)
	check(names.Set("username", marker))
	skills, err := mobileapi.OpenSkillsStore(dir, key)
	check(err)
	_, err = skills.SetEnabled(marker, "skill", true, []mobileapi.SkillDef{{ID: "skill", GloballyEnabled: true}})
	check(err)

	// Photo bytes are normalized before persistence; scan for the exact returned JPEG too.
	var imageBytes bytes.Buffer
	check(jpeg.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 20, 20)), nil))
	photoID, err := docs.RememberPhoto("owner", imageBytes.Bytes(), "image/jpeg")
	check(err)
	photos, err := docs.ResolvePhotos("owner", []string{photoID})
	check(err)
	photoBytes := photos[photoID]
	if len(photoBytes) == 0 {
		t.Fatal("missing normalized photo")
	}
	stickers, err := sticker.Open(dir, key)
	check(err)
	check(stickers.Mark(marker, "2030-01-01"))
	edits, err := photoedit.Open(dir, key)
	check(err)
	check(edits.Mark(marker, "2030-01-01"))
	meter, err := usage.Open(dir, usage.Options{SecretKey: key, Enabled: true})
	check(err)
	_, err = meter.Record(usage.Event{At: now, Feature: marker, Provider: "test"})
	check(err)
	devices, err := desktop.OpenRegistry(dir, key)
	check(err)
	_, _, err = devices.Add(marker, nil)
	check(err)
	archives, err := mydata.Open(dir, key)
	check(err)
	// Export archives are deliberately plaintext downloads. Keep the marker in the
	// encrypted index only; placing it in ZIP contents would conflict with this scan.
	_, err = archives.Put(marker, "export.zip", []byte("non-sensitive export fixture"))
	check(err)

	files := 0
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if filepath.Dir(path) == dir && strings.HasPrefix(entry.Name(), "pre-encrypt-") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() == "whatsapp.db" || entry.Name() == "whatsapp.db-wal" || entry.Name() == "whatsapp.db-shm" {
			return nil
		}
		files++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(marker)) || bytes.Contains(data, photoBytes) {
			t.Errorf("plaintext marker in %s", path)
		}
		return nil
	})
	check(err)
	if files < 35 {
		t.Fatalf("only %d files scanned; expected stores to persist", files)
	}
}
