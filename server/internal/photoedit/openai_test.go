package photoedit

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIEditorSendsMultipartFormWithImageAndPrompt(t *testing.T) {
	wantPNG := []byte{1, 2, 3, 4}
	var gotModel, gotPrompt, gotBackground, gotFilename string
	var gotImage []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatal(err)
		}
		gotModel = r.FormValue("model")
		gotPrompt = r.FormValue("prompt")
		gotBackground = r.FormValue("background")
		f, hdr, err := r.FormFile("image")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		gotFilename = hdr.Filename
		gotImage, _ = io.ReadAll(f)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(wantPNG)}},
		})
	}))
	defer srv.Close()

	c := NewOpenAIEditor("test-key", "")
	c.BaseURL = srv.URL
	srcImage := []byte{9, 9, 9}
	res, err := c.Edit(context.Background(), Request{Image: srcImage, MIME: "image/jpeg", Action: RemoveBackground})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(res.Image, wantPNG) || res.MIME != "image/png" {
		t.Fatalf("result = %+v", res)
	}
	if gotModel != "gpt-image-1-mini" {
		t.Errorf("model = %q", gotModel)
	}
	if !strings.Contains(gotPrompt, "Удали фон") {
		t.Errorf("prompt = %q", gotPrompt)
	}
	if gotBackground != "transparent" {
		t.Errorf("background = %q, want transparent for remove_bg", gotBackground)
	}
	if !strings.HasSuffix(gotFilename, ".jpg") {
		t.Errorf("filename = %q, want a .jpg extension for an image/jpeg source", gotFilename)
	}
	if !bytes.Equal(gotImage, srcImage) {
		t.Error("uploaded image bytes don't match the source photo")
	}
}

func TestOpenAIEditorOpaqueBackgroundForNonRemoveActions(t *testing.T) {
	var gotBackground string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(10 << 20)
		gotBackground = r.FormValue("background")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString([]byte{1})}}})
	}))
	defer srv.Close()
	c := NewOpenAIEditor("test-key", "")
	c.BaseURL = srv.URL
	if _, err := c.Edit(context.Background(), Request{Image: []byte{1}, MIME: "image/png", Action: WhiteBackground}); err != nil {
		t.Fatal(err)
	}
	if gotBackground != "opaque" {
		t.Errorf("background = %q, want opaque", gotBackground)
	}
}

func TestOpenAIEditorNilIsUnsupported(t *testing.T) {
	var c *OpenAIEditor
	if _, err := c.Edit(context.Background(), Request{Image: []byte{1}, Action: Enhance}); err != ErrUnsupported {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
	if NewOpenAIEditor("", "") != nil {
		t.Error("NewOpenAIEditor with an empty key should return nil")
	}
}

func TestOpenAIEditorRequiresImage(t *testing.T) {
	c := NewOpenAIEditor("test-key", "")
	if _, err := c.Edit(context.Background(), Request{Action: Enhance}); err == nil {
		t.Fatal("want an error when no image is given")
	}
}

func TestOpenAIEditorPolicyRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"Your request was rejected by our safety system."}}`))
	}))
	defer srv.Close()
	c := NewOpenAIEditor("test-key", "")
	c.BaseURL = srv.URL
	_, err := c.Edit(context.Background(), Request{Image: []byte{1}, MIME: "image/png", Action: BusinessBackground})
	if err == nil || !strings.Contains(err.Error(), "safety") {
		t.Errorf("got %v, want an error mentioning the safety rejection", err)
	}
}
