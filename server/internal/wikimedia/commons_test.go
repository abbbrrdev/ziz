package wikimedia

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchAcceptsCC0AndDownloadsBytes(t *testing.T) {
	var imgURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"query":{"pages":{"1":{"title":"File:Moon.jpg","imageinfo":[
				{"url":%q,"thumburl":%q,"mime":"image/jpeg",
				 "extmetadata":{"LicenseShortName":{"value":"CC0 1.0"},"Artist":{"value":"<a href=\"x\">Jane Doe</a>"}}}
			]}}}}`, imgURL, imgURL)
		case "/image.jpg":
			w.Write([]byte("FAKEJPEGDATA"))
		}
	}))
	defer srv.Close()
	imgURL = srv.URL + "/image.jpg"

	c := New()
	c.HTTP = srv.Client()
	c.APIBase = srv.URL + "/api"

	img, ok, err := c.Search(context.Background(), "moon")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected a match")
	}
	if string(img.Bytes) != "FAKEJPEGDATA" {
		t.Fatalf("bytes = %q", img.Bytes)
	}
	if img.Author != "Jane Doe" {
		t.Fatalf("author = %q", img.Author)
	}
	if img.License != "CC0 1.0" {
		t.Fatalf("license = %q", img.License)
	}
	if img.Attribution != "Автор: Jane Doe. Лицензия: CC0 1.0 (Wikimedia Commons)" {
		t.Fatalf("attribution = %q", img.Attribution)
	}
}

func TestSearchSkipsDisallowedLicenseAndFallsThroughToOK(t *testing.T) {
	var imgURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"query":{"pages":{
				"1":{"title":"File:A.jpg","imageinfo":[{"url":%q,"thumburl":%q,"mime":"image/jpeg",
					"extmetadata":{"LicenseShortName":{"value":"CC BY-SA 4.0"}}}]},
				"2":{"title":"File:B.jpg","imageinfo":[{"url":%q,"thumburl":%q,"mime":"image/jpeg",
					"extmetadata":{"LicenseShortName":{"value":"CC BY 4.0"}}}]}
			}}}`, imgURL, imgURL, imgURL, imgURL)
		case "/image.jpg":
			w.Write([]byte("DATA"))
		}
	}))
	defer srv.Close()
	imgURL = srv.URL + "/image.jpg"

	c := New()
	c.HTTP = srv.Client()
	c.APIBase = srv.URL + "/api"

	img, ok, err := c.Search(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || img.License != "CC BY 4.0" {
		t.Fatalf("expected the CC BY 4.0 candidate, got ok=%v img=%+v", ok, img)
	}
}

func TestSearchNoAllowedLicenseReturnsOkFalseNotError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"query":{"pages":{"1":{"title":"File:A.jpg","imageinfo":[{"url":"x","mime":"image/jpeg",
			"extmetadata":{"LicenseShortName":{"value":"All rights reserved"}}}]}}}}`)
	}))
	defer srv.Close()

	c := New()
	c.HTTP = srv.Client()
	c.APIBase = srv.URL

	_, ok, err := c.Search(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("expected ok=false for an unlicensed image, not an error")
	}
}

func TestLicenseAllowed(t *testing.T) {
	cases := map[string]bool{
		"Public domain":       true,
		"PDM 1.0":             true,
		"CC0 1.0":             true,
		"CC BY 4.0":           true,
		"CC BY 2.0":           true,
		"CC BY-SA 4.0":        false,
		"CC BY-NC 4.0":        false,
		"CC BY-NC-SA":         false,
		"CC BY-ND 4.0":        false,
		"":                    false,
		"All rights reserved": false,
	}
	for license, want := range cases {
		if got := licenseAllowed(license); got != want {
			t.Errorf("licenseAllowed(%q) = %v, want %v", license, got, want)
		}
	}
}

func TestCleanArtistStripsHTML(t *testing.T) {
	got := cleanArtist(`<a href="//commons.wikimedia.org/wiki/User:Jane">Jane Doe</a>`)
	if got != "Jane Doe" {
		t.Errorf("cleanArtist = %q", got)
	}
	if got := cleanArtist("Plain &amp; Simple"); got != "Plain & Simple" {
		t.Errorf("cleanArtist entity decode failed: %q", got)
	}
}

func TestAttributionText(t *testing.T) {
	if got := attributionText("Jane Doe", "CC BY 4.0"); got != "Автор: Jane Doe. Лицензия: CC BY 4.0 (Wikimedia Commons)" {
		t.Errorf("attributionText = %q", got)
	}
	if got := attributionText("", "CC0 1.0"); got != "Лицензия: CC0 1.0 (Wikimedia Commons)" {
		t.Errorf("attributionText(no author) = %q", got)
	}
}
