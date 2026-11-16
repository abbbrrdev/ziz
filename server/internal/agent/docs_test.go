package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
)

type fakeDocsActions struct {
	createOwner, createTitle string
	createSpec               docgen.Spec
	updateID, updateTitle    string
	updateSpec               docgen.Spec
	patchID, patchTitle      string
	patchOps                 []docgen.XlsxPatchOp
	findID, findSheet        string
	findQuery, findColumn    string
	genOwner                 string
	genReq                   GenerateRequest
	deleted                  []string
}

func (f *fakeDocsActions) Create(_ context.Context, owner, title string, spec docgen.Spec) (DocResult, error) {
	f.createOwner, f.createTitle, f.createSpec = owner, title, spec
	return DocResult{ID: "doc1", Kind: string(spec.Kind), Title: title, Filename: title + ".xlsx", URL: "https://ziz.example.kz/d/tok1", Summary: "1 лист"}, nil
}

func (f *fakeDocsActions) Update(_ context.Context, _, id, title string, spec docgen.Spec) (DocResult, error) {
	f.updateID, f.updateTitle, f.updateSpec = id, title, spec
	return DocResult{ID: id, Kind: string(spec.Kind), URL: "https://ziz.example.kz/d/tok1"}, nil
}

func (f *fakeDocsActions) UpdatePatch(_ context.Context, _, id, title string, ops []docgen.XlsxPatchOp) (DocResult, error) {
	f.patchID, f.patchTitle, f.patchOps = id, title, ops
	return DocResult{ID: id, Kind: "xlsx", URL: "https://ziz.example.kz/d/tok1"}, nil
}

func (f *fakeDocsActions) Generate(_ context.Context, owner string, req GenerateRequest) (DocResult, error) {
	f.genOwner, f.genReq = owner, req
	return DocResult{ID: "doc1", Kind: req.Kind, Title: "Луна", URL: "https://ziz.example.kz/d/tok1"}, nil
}

func (f *fakeDocsActions) Find(_, id, sheet, query, column string) (DocFindResult, error) {
	f.findID, f.findSheet, f.findQuery, f.findColumn = id, sheet, query, column
	return DocFindResult{Matches: []docgen.RowMatch{{Row: 3, Values: []any{"Продукты", 15000.0}}}, TotalMatches: 1}, nil
}

func (f *fakeDocsActions) Get(_, id string) (DocResult, docgen.Spec, error) {
	spec := docgen.Spec{Kind: docgen.Xlsx, Xlsx: &docgen.XlsxSpec{Sheets: []docgen.Sheet{{Name: "Лист1"}}}}
	return DocResult{ID: id, Kind: "xlsx", Title: "Траты"}, spec, nil
}

func (f *fakeDocsActions) List(string) []DocResult { return []DocResult{{ID: "doc1"}} }

func (f *fakeDocsActions) Delete(_, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeDocsActions) PendingPhotos(string) []docstore.PendingPhoto {
	return []docstore.PendingPhoto{{ID: "p1"}}
}

func TestDocCreateParsesSpecByKindAndReturnsServerURL(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)

	in := json.RawMessage(`{"kind":"xlsx","title":"Расходы ноябрь","spec":{"sheets":[{"name":"Расходы","columns":[{"name":"Сумма","type":"money_kzt"}],"rows":[[15000]]}]}}`)
	out, err := a.toolIndex["doc_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.createOwner != "tg:1" || fake.createTitle != "Расходы ноябрь" {
		t.Fatalf("input = %#v", fake)
	}
	if fake.createSpec.Kind != docgen.Xlsx || fake.createSpec.Xlsx == nil || len(fake.createSpec.Xlsx.Sheets) != 1 {
		t.Fatalf("spec not parsed: %#v", fake.createSpec)
	}
	result := out.(DocResult)
	if result.URL != "https://ziz.example.kz/d/tok1" {
		t.Fatalf("result = %#v", result)
	}
}

func TestDocCreateRejectsUnknownKind(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetDocsActions(&fakeDocsActions{})
	in := json.RawMessage(`{"kind":"pdf","title":"x","spec":{}}`)
	if _, err := a.toolIndex["doc_create"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err == nil {
		t.Fatal("expected an error for an unknown kind")
	}
}

func TestDocUpdateParsesSpecAndForwardsID(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)
	in := json.RawMessage(`{"id":"doc1","kind":"docx","title":"","spec":{"blocks":[{"type":"paragraph","text":"x"}]}}`)
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err != nil {
		t.Fatal(err)
	}
	if fake.updateID != "doc1" || fake.updateSpec.Kind != docgen.Docx || fake.updateSpec.Docx == nil {
		t.Fatalf("update input = %#v", fake)
	}
}

func TestDocToolsKeepNewDocumentsSeparateFromExplicitEdits(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)
	newTable := json.RawMessage(`{"kind":"xlsx","title":"Траты за ноябрь","spec":{"sheets":[{"name":"Траты","columns":[{"name":"Сумма","type":"money_kzt"}],"rows":[[2500]]}]}}`)

	// «Сделай таблицу» must create a new document, even when the model
	// accidentally tries to update an earlier one first.
	newCtx := toolCtx{handle: "tg:1", userText: "Сделай таблицу бюджета"}
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, newCtx, json.RawMessage(`{"id":"old-doc","patch":[{"op":"add_rows","sheet":"Траты","rows":[["Такси",2500]]}]}`)); err == nil || !strings.Contains(err.Error(), "новый документ") {
		t.Fatalf("new request must reject doc_update, err=%v", err)
	}
	if _, err := a.toolIndex["doc_create"].run(context.Background(), a, newCtx, newTable); err != nil {
		t.Fatalf("new request must create: %v", err)
	}
	if fake.createTitle != "Траты за ноябрь" {
		t.Fatalf("create title = %q", fake.createTitle)
	}

	// The object, not «сделай», selects the operation: a column belongs to
	// an existing table, while a table is a new document.
	columnCtx := toolCtx{handle: "tg:1", userText: "Сделай колонку категория"}
	if _, err := a.toolIndex["doc_create"].run(context.Background(), a, columnCtx, newTable); err == nil || !strings.Contains(err.Error(), "правку") {
		t.Fatalf("column request must reject doc_create, err=%v", err)
	}
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, columnCtx, json.RawMessage(`{"id":"old-doc","patch":[{"op":"add_column","sheet":"Траты","name":"Категория","type":"text"}]}`)); err != nil {
		t.Fatalf("column request must update: %v", err)
	}

	// «Добавь в прошлую» must update an existing document, never create one.
	editCtx := toolCtx{handle: "tg:1", userText: "Добавь такси в прошлую таблицу"}
	if _, err := a.toolIndex["doc_create"].run(context.Background(), a, editCtx, newTable); err == nil || !strings.Contains(err.Error(), "правку") {
		t.Fatalf("explicit edit must reject doc_create, err=%v", err)
	}
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, editCtx, json.RawMessage(`{"id":"old-doc","patch":[{"op":"add_rows","sheet":"Траты","rows":[["Такси",2500]]}]}`)); err != nil {
		t.Fatalf("explicit edit must update: %v", err)
	}
	if fake.patchID != "old-doc" {
		t.Fatalf("updated document = %q", fake.patchID)
	}

	// A reply to the document link is also an explicit edit context, even if
	// the reply itself is terse.
	replyCtx := toolCtx{handle: "tg:1", userText: "ещё одну строку\n" + DocumentReplyContext}
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, replyCtx, json.RawMessage(`{"id":"old-doc","patch":[{"op":"add_rows","sheet":"Траты","rows":[["Метро",120]]}]}`)); err != nil {
		t.Fatalf("document reply must update: %v", err)
	}
}

func TestDocToolsAskWhenDocumentIntentIsUnclear(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetDocsActions(&fakeDocsActions{})
	_, err := a.toolIndex["doc_create"].run(context.Background(), a,
		toolCtx{handle: "tg:1", userText: "Оформи расходы за ноябрь"},
		json.RawMessage(`{"kind":"xlsx","title":"Траты","spec":{"sheets":[]}}`))
	if err == nil || !strings.Contains(err.Error(), "ask_choice") {
		t.Fatalf("unclear request must ask for a choice, err=%v", err)
	}
}

func TestDocGetMergesMetadataAndSpec(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetDocsActions(&fakeDocsActions{})
	in := json.RawMessage(`{"id":"doc1"}`)
	out, err := a.toolIndex["doc_get"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if m["id"] != "doc1" || m["title"] != "Траты" {
		t.Fatalf("out = %#v", m)
	}
	spec, ok := m["spec"].(map[string]any)
	if !ok {
		t.Fatalf("spec in out = %#v", m["spec"])
	}
	sheets, ok := spec["sheets"].([]docgen.AbbreviatedSheet)
	if !ok || len(sheets) != 1 {
		t.Fatalf("sheets in out = %#v", spec["sheets"])
	}
}

func TestDocUpdateWithPatchCallsUpdatePatchNotUpdate(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)
	in := json.RawMessage(`{"id":"doc1","patch":[{"op":"add_rows","sheet":"Расходы","rows":[["x",1]]}]}`)
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err != nil {
		t.Fatal(err)
	}
	if fake.patchID != "doc1" || len(fake.patchOps) != 1 || fake.patchOps[0].Op != "add_rows" {
		t.Fatalf("patch input = %#v", fake)
	}
	if fake.updateID != "" {
		t.Fatalf("expected Update not to be called when patch is given, got updateID=%q", fake.updateID)
	}
}

func TestDocUpdateWithoutSpecOrPatchFails(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetDocsActions(&fakeDocsActions{})
	in := json.RawMessage(`{"id":"doc1"}`)
	if _, err := a.toolIndex["doc_update"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err == nil {
		t.Fatal("expected an error when neither spec nor patch is given")
	}
}

func TestDocFindForwardsArgsAndReturnsMatches(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)
	in := json.RawMessage(`{"doc_id":"doc1","sheet":"Расходы","query":"продукт","column":"Категория"}`)
	out, err := a.toolIndex["doc_find"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.findID != "doc1" || fake.findSheet != "Расходы" || fake.findQuery != "продукт" || fake.findColumn != "Категория" {
		t.Fatalf("find input = %#v", fake)
	}
	res := out.(DocFindResult)
	if res.TotalMatches != 1 || len(res.Matches) != 1 || res.Matches[0].Row != 3 {
		t.Fatalf("result = %#v", res)
	}
}

func TestDocGenerateForwardsRequest(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)
	in := json.RawMessage(`{"kind":"pptx","topic":"Луна","details":"8 слайдов","size":8,"audience":"школьники","language":"ru"}`)
	out, err := a.toolIndex["doc_generate"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.genOwner != "tg:1" || fake.genReq != (GenerateRequest{Kind: "pptx", Topic: "Луна", Details: "8 слайдов", Size: 8, Audience: "школьники", Language: "ru"}) {
		t.Fatalf("request = %#v", fake.genReq)
	}
	result := out.(DocResult)
	if result.URL != "https://ziz.example.kz/d/tok1" {
		t.Fatalf("result = %#v", result)
	}
}

func TestDocDeleteForwardsID(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeDocsActions{}
	a.SetDocsActions(fake)
	in := json.RawMessage(`{"id":"doc1"}`)
	if _, err := a.toolIndex["doc_delete"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err != nil {
		t.Fatal(err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "doc1" {
		t.Fatalf("deleted = %v", fake.deleted)
	}
}

func TestDocPhotosListsPending(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetDocsActions(&fakeDocsActions{})
	out, err := a.toolIndex["doc_photos"].run(context.Background(), a, toolCtx{handle: "tg:1"}, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	list := out.([]docstore.PendingPhoto)
	if len(list) != 1 || list[0].ID != "p1" {
		t.Fatalf("list = %#v", list)
	}
}

// Review-style guard, same as sites/helpers: without SetDocsActions the
// tools must not exist at all, not just fail at run-time.
func TestDocToolsAbsentWithoutDocsActions(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	for _, name := range []string{"doc_create", "doc_update", "doc_get", "doc_find", "doc_generate", "doc_list", "doc_delete", "doc_photos"} {
		if _, ok := a.toolIndex[name]; ok {
			t.Fatalf("tool %s present without SetDocsActions", name)
		}
	}
}
