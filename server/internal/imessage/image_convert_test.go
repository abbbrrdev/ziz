package imessage

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBridgeConvertsHEICWithSIPSBeforeRelay(t *testing.T) {
	source := filepath.Join(t.TempDir(), "shirt.heic")
	if err := os.WriteFile(source, []byte("not-a-real-heic"), 0o600); err != nil {
		t.Fatal(err)
	}
	var command string
	var gotArgs []string
	var output string
	b := &Bridge{runImageCommand: func(_ context.Context, name string, args ...string) error {
		command, gotArgs = name, append([]string(nil), args...)
		output = args[len(args)-1]
		return os.WriteFile(output, testJPEG(t), 0o600)
	}}

	image, mime, err := b.readIncomingImage(context.Background(), "file://"+source, "image/heic")
	if err != nil {
		t.Fatal(err)
	}
	if command != "sips" {
		t.Fatalf("command = %q, want sips", command)
	}
	wantArgs := []string{"-s", "format", "jpeg", source, "--out", output}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("sips args = %#v, want %#v", gotArgs, wantArgs)
	}
	if mime != "image/jpeg" || !bytes.HasPrefix(image, []byte{0xff, 0xd8, 0xff}) {
		t.Fatalf("converted photo = mime %q, bytes %x", mime, image[:min(3, len(image))])
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("temporary JPEG was not removed: %v", err)
	}
}

func TestReadImageAttachmentExpandsTildeAndFileURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	relative := filepath.Join("Library", "Messages", "Attachments", "фото\u00a0футболки.jpg")
	path := filepath.Join(home, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("image-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []string{
		"~/" + relative,
		(&url.URL{Scheme: "file", Host: "~", Path: "/" + relative}).String(),
		(&url.URL{Scheme: "file", Path: "/~/" + relative}).String(),
	}
	for _, raw := range cases {
		t.Run(raw[:min(8, len(raw))], func(t *testing.T) {
			got, err := readImageAttachment(raw)
			if err != nil || string(got) != "image-bytes" {
				t.Fatalf("readImageAttachment(%q) = %q, %v", raw, got, err)
			}
		})
	}
}

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
