package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/mydata"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/usage"
)

func TestMyDataExportExcludesDocumentTokenAndKeepsFile(t *testing.T) {
	a := newMyDataTestApp(t)
	doc, rendered, err := a.docStore.Create("tg:one", "Личный список", testXlsxSpec())
	if err != nil {
		t.Fatal(err)
	}
	m := newMyDataTestManager(a)
	bundle, err := m.exportBundle("tg:one")
	if err != nil {
		t.Fatal(err)
	}
	archive, err := mydata.BuildZIP(bundle)
	if err != nil {
		t.Fatal(err)
	}
	files := zipFiles(t, archive)
	for name, data := range files {
		if bytes.Contains(data, []byte(doc.Token)) || bytes.Contains(data, []byte("refresh-secret")) {
			t.Fatalf("archive file %s includes a bearer secret", name)
		}
	}
	if got := files["documents/"+doc.ID+"/"+doc.Filename]; !bytes.Equal(got, rendered) {
		t.Fatalf("document file = %d bytes, want rendered %d", len(got), len(rendered))
	}
	profile := string(files["data/profile.json"])
	if !strings.Contains(profile, "tg:one") || strings.Contains(profile, "tg:two") {
		t.Fatalf("profile export is not owner-scoped: %s", profile)
	}
}

func TestMyDataDeleteClearsOwnerAndLeavesOtherUser(t *testing.T) {
	a := newMyDataTestApp(t)
	archiveTokens := map[string]string{}
	for _, owner := range []string{"tg:one", "tg:two"} {
		if err := a.memory.Remember(owner, "память "+owner, "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, _, err := a.docStore.Create(owner, "Документ "+owner, testXlsxSpec()); err != nil {
			t.Fatal(err)
		}
		if _, err := a.usage.RecordContext(usage.With(context.Background(), owner, usage.FeatureChat), usage.Event{Provider: "openai", Model: "gpt-6-luna", Requests: 1}); err != nil {
			t.Fatal(err)
		}
		token, err := a.exports.Put(owner, owner+".zip", []byte("archive"))
		if err != nil {
			t.Fatal(err)
		}
		archiveTokens[owner] = token
	}
	m := newMyDataTestManager(a)
	m.pending["tg:one"] = dataDeletePending{token: "server-token", expires: time.Now().Add(time.Minute)}
	if _, err := m.Delete(context.Background(), "tg:one", "[Нажал «Удалить» в карточке «Удалить все мои данные навсегда?»] mydata_delete:server-token"); err != nil {
		t.Fatal(err)
	}
	if _, _, exists := a.store.Personal("tg:one"); exists || len(a.docStore.List("tg:one")) != 0 || len(a.memory.Facts("tg:one")) != 0 {
		t.Fatal("owner data remains after deletion")
	}
	if rows, err := a.usage.EventsForUser("tg:one"); err != nil || len(rows) != 0 {
		t.Fatalf("owner usage = %#v, %v", rows, err)
	}
	if _, _, err := a.exports.Get(archiveTokens["tg:one"]); err == nil {
		t.Fatal("owner archive remains after deletion")
	}
	if _, _, exists := a.store.Personal("tg:two"); !exists || len(a.docStore.List("tg:two")) != 1 || len(a.memory.Facts("tg:two")) != 1 {
		t.Fatal("other user's persisted data was changed")
	}
	if _, _, err := a.exports.Get(archiveTokens["tg:two"]); err != nil {
		t.Fatal("other user's archive was deleted")
	}
	if rows, err := a.usage.EventsForUser("tg:two"); err != nil || len(rows) != 1 {
		t.Fatalf("other usage = %#v, %v", rows, err)
	}
}

func TestMyDataDeleteRequiresOpaqueButtonValue(t *testing.T) {
	a := newMyDataTestApp(t)
	m := newMyDataTestManager(a)
	m.pending["tg:one"] = dataDeletePending{token: "server-token", expires: time.Now().Add(time.Minute)}
	if _, err := m.Delete(context.Background(), "tg:one", "[Нажал «Да» в карточке «Удалить все мои данные навсегда?»] да"); err == nil {
		t.Fatal("plain yes unexpectedly deleted data")
	}
	if _, _, exists := a.store.Personal("tg:one"); !exists {
		t.Fatal("data changed after a forged confirmation")
	}
}

// fakeOwnerEraser lets eraseOwnerData's logic be tested without a real
// docstore/sites Service — the whole point of depending on the narrow
// ownerDataEraser interface instead of either concrete type.
type fakeOwnerEraser struct {
	deleted    int
	deleteErr  error
	pendingErr error
}

func (f fakeOwnerEraser) DeleteAll(string) (int, error)    { return f.deleted, f.deleteErr }
func (f fakeOwnerEraser) DeletePendingPhotos(string) error { return f.pendingErr }

func TestEraseOwnerDataReturnsPendingErrorOnlyWhenDeleteSucceeded(t *testing.T) {
	n, err := eraseOwnerData(fakeOwnerEraser{deleted: 3, pendingErr: errors.New("pending boom")}, "tg:one")
	if n != 3 || err == nil || err.Error() != "pending boom" {
		t.Fatalf("got n=%d err=%v, want n=3 err=pending boom", n, err)
	}

	n, err = eraseOwnerData(fakeOwnerEraser{deleted: 2, deleteErr: errors.New("delete boom"), pendingErr: errors.New("pending boom")}, "tg:one")
	if n != 2 || err == nil || err.Error() != "delete boom" {
		t.Fatalf("got n=%d err=%v, want n=2 err=delete boom (DeleteAll's error must win)", n, err)
	}

	n, err = eraseOwnerData(fakeOwnerEraser{deleted: 5}, "tg:one")
	if n != 5 || err != nil {
		t.Fatalf("got n=%d err=%v, want n=5 err=nil", n, err)
	}
}

func newMyDataTestApp(t *testing.T) *app {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"tg:one", "tg:two"} {
		if err := st.AppendHistory(owner, store.Turn{Role: "user", Text: "private " + owner, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	docs, err := docstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mem, err := memory.Open(dir, bytes.Repeat([]byte{1}, 32), 30, nil)
	if err != nil {
		t.Fatal(err)
	}
	used, err := usage.Open(dir, usage.Options{Enabled: true, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	exports, err := mydata.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &app{cfg: &config.Config{DataDir: dir, Location: time.UTC}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), store: st, memory: mem, docStore: docs, usage: used, exports: exports}
}

func newMyDataTestManager(a *app) *myDataManager {
	return &myDataManager{a: a, now: time.Now, pending: map[string]dataDeletePending{}}
}

func testXlsxSpec() docgen.Spec {
	return docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{Name: "Данные", Columns: []docgen.Column{{Name: "Текст", Type: docgen.ColText}}, Rows: [][]any{{"личные данные"}}}}}}
}

func zipFiles(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, file := range r.File {
		body, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name], err = io.ReadAll(body)
		_ = body.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}
