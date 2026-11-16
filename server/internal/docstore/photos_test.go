package docstore

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/docgen"
)

func jpegFixture(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			im.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 10, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, im, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRememberAndResolvePhoto(t *testing.T) {
	s := openTestStore(t)
	id, err := s.RememberPhoto("tg:1", jpegFixture(t), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListPendingPhotos("tg:1")
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("list = %+v, err=%v", list, err)
	}
	photos, err := s.ResolvePhotos("tg:1", []string{id})
	if err != nil || len(photos[id]) == 0 {
		t.Fatalf("resolve = %v, err=%v", photos, err)
	}
	// Another owner must never see or resolve someone else's pending photo.
	if list, _ := s.ListPendingPhotos("tg:2"); len(list) != 0 {
		t.Fatalf("expected no photos for a different owner, got %+v", list)
	}
	if _, err := s.ResolvePhotos("tg:2", []string{id}); err == nil {
		t.Fatal("expected an error resolving another owner's photo id")
	}
}

func TestResolvePhotosMissingIDIsClearError(t *testing.T) {
	s := openTestStore(t)
	if _, err := s.ResolvePhotos("tg:1", []string{"missing"}); err == nil {
		t.Fatal("expected an error for a missing photo id")
	}
}

func TestPendingPhotoExpiresAfterTTL(t *testing.T) {
	s := openTestStore(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return start }
	id, err := s.RememberPhoto("tg:1", jpegFixture(t), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return start.Add(pendingPhotoTTL + time.Hour) }
	if _, err := s.ResolvePhotos("tg:1", []string{id}); err == nil {
		t.Fatal("expected the pending photo to have expired")
	}
}

func TestPendingPhotoPerUserLimit(t *testing.T) {
	s := openTestStore(t)
	for i := 0; i < maxPendingPhotos; i++ {
		if _, err := s.RememberPhoto("tg:1", jpegFixture(t), "image/jpeg"); err != nil {
			t.Fatalf("photo %d: %v", i, err)
		}
	}
	if _, err := s.RememberPhoto("tg:1", jpegFixture(t), "image/jpeg"); err == nil {
		t.Fatal("expected the pending-photo limit to reject one more")
	}
}

func TestPptxCreateUsesPendingPhoto(t *testing.T) {
	s := openTestStore(t)
	id, err := s.RememberPhoto("tg:1", jpegFixture(t), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	spec := docgen.Spec{Kind: docgen.Pptx, Pptx: &docgen.PptxSpec{Slides: []docgen.Slide{
		{Layout: docgen.LayoutImage, PhotoID: id, Caption: "Фото"},
	}}}
	doc, data, err := s.Create("tg:1", "Презентация", spec)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != docgen.Pptx || len(data) == 0 {
		t.Fatalf("doc = %+v", doc)
	}
}
