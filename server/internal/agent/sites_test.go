package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/sites"
)

type fakeSitesActions struct {
	owner, kind, text string
}

func (f *fakeSitesActions) Create(_ context.Context, owner, kind, text string) (sites.Result, error) {
	f.owner, f.kind, f.text = owner, kind, text
	return sites.Result{Site: sites.Site{Slug: "opaque"}, URL: "https://ziz.example.kz/i/opaque", QRURL: "https://ziz.example.kz/i/opaque/qr.svg"}, nil
}
func (f *fakeSitesActions) Update(context.Context, string, string, string) (sites.Result, error) {
	return sites.Result{}, nil
}
func (f *fakeSitesActions) List(string) []sites.Result                 { return nil }
func (f *fakeSitesActions) Hide(string, string) (sites.Result, error)  { return sites.Result{}, nil }
func (f *fakeSitesActions) RSVPs(string, string) ([]sites.RSVP, error) { return nil, nil }

func TestSiteCreateUsesServerGeneratedLink(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeSitesActions{}
	a.SetSitesActions(fake)
	out, err := a.toolIndex["site_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"kind":"wedding","text":"Алия и Алан"}`))
	if err != nil {
		t.Fatal(err)
	}
	if fake.owner != "tg:1" || fake.kind != "wedding" || fake.text != "Алия и Алан" {
		t.Fatalf("input = %#v", fake)
	}
	result := out.(sites.Result)
	if result.URL != "https://ziz.example.kz/i/opaque" || result.QRURL == "" {
		t.Fatalf("result = %#v", result)
	}

	defs := groupToolDefs(a.toolDefs)
	for _, def := range defs {
		if def.Name == "site_create" || def.Name == "site_rsvp_list" {
			t.Fatalf("private site tool exposed in group: %s", def.Name)
		}
	}
}

func TestSitePreviewStylesShowsRichButtons(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetSitesActions(&fakeSitesActions{})
	rich := &fakeRichActions{}
	a.SetRichActions(rich)
	_, err := a.toolIndex["site_preview_styles"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{"slug":"opaque","kind":"wedding"}`))
	if err != nil {
		t.Fatal(err)
	}
	if rich.n != 1 || len(rich.last.Items) < 2 || rich.last.Items[0].Choice == "" {
		t.Fatalf("card = %#v", rich.last)
	}
}
