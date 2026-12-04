package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/docstore"
)

// DocResult is the one shape doc_create/doc_update/doc_get/doc_list ever
// show the model — deliberately never the raw internal/docstore.Doc, which
// also carries Owner and the download Token as separate fields. URL already
// has the token baked in (same "model pastes it verbatim" convention as
// internal/sites.Result.URL); nothing else here is sensitive.
type DocResult struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	URL       string `json:"url"`
	Summary   string `json:"summary"`
	SizeKB    int    `json:"size_kb"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
}

// DocFindResult is doc_find's output — up to docgen.MaxFindMatches rows
// with their row numbers (ready to feed into doc_update's patch ops) plus
// the real total, so the model knows whether it saw every match.
type DocFindResult struct {
	Matches      []docgen.RowMatch `json:"matches"`
	TotalMatches int               `json:"total_matches"`
}

// DocsActions is implemented by internal/app's document manager. It already
// delivered the rendered file to chat as a document attachment by the time
// Create/Update return — the model only ever sees DocResult, never bytes.
type DocsActions interface {
	Create(ctx context.Context, owner, title string, spec docgen.Spec) (DocResult, error)
	Update(ctx context.Context, owner, id, title string, spec docgen.Spec) (DocResult, error)
	UpdatePatch(ctx context.Context, owner, id, title string, ops []docgen.XlsxPatchOp) (DocResult, error)
	// Generate writes a document's content itself (задача 30b) — the main
	// model passes only topic/details/size, and the returned DocResult is
	// already a delivered document, same as Create's.
	Generate(ctx context.Context, owner string, req GenerateRequest) (DocResult, error)
	Find(owner, id, sheet, query, column string) (DocFindResult, error)
	Get(owner, id string) (DocResult, docgen.Spec, error)
	List(owner string) []DocResult
	Delete(owner, id string) error
	PendingPhotos(owner string) []docstore.PendingPhoto
}

func (a *Agent) SetDocsActions(actions DocsActions) {
	a.docs = actions
	if _, exists := a.toolIndex["doc_create"]; !exists {
		for _, t := range docTools() {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

var errNoDocs = errors.New("[internal note — do not quote, reply in the user's language] documents disabled (requires ZIZ_DOCS=on)")

// DocumentReplyContext is appended by channel ingress only when a message is
// a reply to one of Ziz's own /d/<token> links. It lets document tools treat
// a terse reply as an edit without guessing from unrelated chat history.
const DocumentReplyContext = "[ziz:document-reply]"

// documentAction makes document creation versus editing explicit at the tool
// boundary too. A generic "сделай" is not enough: its object decides whether
// the request is for a new file or a part of an existing document.
type documentAction uint8

const (
	documentActionUnclear documentAction = iota
	documentActionCreate
	documentActionUpdate
)

func requestedDocumentAction(text string) documentAction {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
	for _, word := range words {
		// An explicit reference wins over a creation verb: "сделай в эту
		// таблицу" is plainly an edit, while "создай таблицу и добавь…"
		// remains a new document.
		if strings.HasPrefix(word, "эт") || strings.HasPrefix(word, "прошл") || strings.HasPrefix(word, "предыдущ") {
			return documentActionUpdate
		}
	}
	if strings.Contains(text, DocumentReplyContext) {
		return documentActionUpdate
	}
	for _, word := range words {
		// The first concrete action or object decides the request. Thus
		// "сделай таблицу с колонкой" creates a table, but "сделай
		// колонку" edits the existing table.
		if strings.HasPrefix(word, "добав") || strings.HasPrefix(word, "поменя") || strings.HasPrefix(word, "измени") || strings.HasPrefix(word, "исправ") || strings.HasPrefix(word, "дополни") || strings.HasPrefix(word, "обнови") || strings.HasPrefix(word, "удали") {
			return documentActionUpdate
		}
		if documentElementWord(word) {
			return documentActionUpdate
		}
		if documentFileWord(word) {
			return documentActionCreate
		}
	}
	return documentActionUnclear
}

func documentElementWord(word string) bool {
	for _, prefix := range []string{"колон", "столбц", "строк", "лист", "слайд", "итог", "заголов", "жирн", "курсив", "ячей", "формул", "диаграм", "абзац", "пункт", "шрифт", "цвет", "текст", "блок", "раздел", "график", "сумм"} {
		if strings.HasPrefix(word, prefix) {
			return true
		}
	}
	return false
}

func documentFileWord(word string) bool {
	for _, prefix := range []string{"таблиц", "документ", "презентац", "план", "отч"} {
		if strings.HasPrefix(word, prefix) {
			return true
		}
	}
	return false
}

func requireDocumentAction(userText string, want documentAction) error {
	if strings.TrimSpace(userText) == "" { // direct tool calls and legacy tests have no chat text
		return nil
	}
	switch got := requestedDocumentAction(userText); {
	case got == want:
		return nil
	case got == documentActionCreate:
		return errors.New("[internal note — do not quote, reply in the user's language] the person is asking for a new document: don't change the previous one, use doc_create or doc_generate")
	case got == documentActionUpdate:
		return errors.New("[internal note — do not quote, reply in the user's language] the person explicitly asks for edits to the previous document: first find it through doc_list/doc_get, then use doc_update; don't create a new document")
	default:
		return errors.New("[internal note — do not quote, reply in the user's language] it's unclear if a new document or edits to the previous one are needed: first call ask_choice with options 'New table' and 'Add to the previous one', then wait for a choice")
	}
}

const docSpecDescription = `kind: xlsx, docx или pptx. title — короткое русское название без даты и расширения (дату в имени файла и
расширение добавит код). spec — JSON по kind:
xlsx: {"sheets":[{"name":str,"columns":[{"name":str,"type":"text|number|money_kzt|date|percent","width":число?}],
"rows":[[...]],"totals":[...]?,"chart":{"type":"bar|pie","title":str,"category_column":int,"value_column":int}?}]}.
Любая ячейка-строка, начинающаяся с "=", — настоящая формула Excel (SUM, AVERAGE, SUMIF и т.п.), а не посчитанное
число; money_kzt сам получит формат "₸" с пробелами между тысячами; date — строка ГГГГ-ММ-ДД. До 20 листов, до 5000
строк на лист.
docx: {"blocks":[{"type":"heading|paragraph|bullet_list|numbered_list|checklist|table|page_break", ...}]}. heading:
level (1-3) + text. paragraph: text. bullet_list/numbered_list: items []string. checklist: items []string + checked
[]bool (той же длины, можно не указывать). table: table:{header:[]string,rows:[][]string}. Примерно до 50 страниц.
pptx: {"slides":[{"layout":"title|bullets|two_columns|big_number|image|quote|closing", ...}]}. title: title+subtitle.
bullets: title+bullets (до 6 пунктов, иначе раздели на два слайда). two_columns: title,left_title,left,right_title,
right (до 6 пунктов в каждой колонке). big_number: number+caption?+title?. image: photo_id (узнай через doc_photos)
+caption?. quote: quote+author?. closing: title+subtitle?. До 30 слайдов.
Это инструмент ТОЛЬКО для нового документа. Объект решает действие: «сделай/создай таблицу, документ, презентацию,
план или отчёт» — новый файл; «сделай/создай колонку, строку, лист, слайд, итог, заголовок, жирным» — правка прежнего
файла через doc_update. Сам глагол «сделай/создай/составь» ничего не решает. Для явных правок («добавь», «поменяй»,
«дополни», «в эту/прошлую таблицу») не используй его — сначала найди прежний документ и вызови doc_update. Если
намерение неясно, вызови ask_choice с кнопками «Новая таблица» и «Дополнить прошлую», не создавай и не меняй файл до выбора.
Личные трекеры, бюджеты и планы-органайзеры («таблица расходов», «бюджет поездки», «план поездки по дням», список
дел) — это doc_create, даже без единой цифры от человека: не перекладывай их на doc_generate, который сам придумывает
содержательный текст по теме. Если для такого нового документа не хватает деталей (например, дат и места поездки
или списка трат), сразу создай полезный незаполненный шаблон с подходящими разделами и полями; не выдумывай личные
данные, даты, места или суммы. После создания предложи заполнить его вместе. Файл уже отправлен в чат отдельным сообщением-документом — не говори
«прикрепляю», просто коротко подтверди (например «Готово: {filename} — {summary}»). url — готовая ссылка на
скачивание; вставь её в ответ отдельной строкой как есть, без markdown-ссылки и без текста на той же строке — код
уже её построил, не перестраивай и не печатай сама.`

const docPatchDescription = `Для таблиц больше 200 строк весь spec в doc_update не принимается (ошибка) — используй patch:
список операций, каждая — объект с "op" и нужными полями, применяются по очереди к уже сохранённому spec на сервере:
add_column {sheet, name, type, width?, index?, default?} — index (с 1) необязателен, по умолчанию в конец;
существующим строкам ставится default или 0/"" по типу. rename_column {sheet, column, name} — column: старое имя.
delete_column {sheet, column}. add_rows {sheet, rows:[[...]], index?} — index необязателен, по умолчанию в конец
(перед итоговой строкой). update_cells {sheet, cells:[{row,column,value}]} — row с 1, без учёта шапки — НОМЕР СТРОКИ
узнай через doc_find, не угадывай и не считай сам по сокращённому spec из doc_get. delete_rows {sheet, row_nums:[...]}
— тоже через doc_find. set_formula {sheet, column, formula, target?} — target "totals" (по умолчанию) или номер
строки. add_sheet {name, columns:[{name,type,width?}]}. rename_sheet {sheet, name}. После add_rows/delete_rows
формулы в итоговой строке с диапазоном вроде "=SUM(B2:B3000)" сам код пересчитывает на новый диапазон — отдельно
звать set_formula для этого не нужно. Для таблиц ≤200 строк и для docx/pptx можно и дальше слать spec целиком, как
раньше.`

func docTools() []tool {
	return []tool{
		docGenerateTool(),
		{
			def: claude.Tool{Name: "doc_create", Description: "Создать настоящий файл Excel/Word/PowerPoint по просьбе и прислать его в чат. " + docSpecDescription,
				InputSchema: schema(`{"type":"object","required":["kind","title","spec"],"properties":{
					"kind":{"type":"string","enum":["xlsx","docx","pptx"]},
					"title":{"type":"string"},
					"spec":{"type":"object"}}}`)},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				if err := requireDocumentAction(tc.userText, documentActionCreate); err != nil {
					return nil, err
				}
				var p struct {
					Kind, Title string
					Spec        json.RawMessage
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				spec, err := buildDocSpec(p.Kind, p.Spec)
				if err != nil {
					return nil, err
				}
				return a.docs.Create(ctx, tc.handle, p.Title, spec)
			},
		},
		{
			def: claude.Tool{Name: "doc_update", Description: "Изменить уже созданный документ — когда человек просит добавить, поменять, дополнить, говорит «в эту/прошлую таблицу» или отвечает на сообщение с документом. Объект решает действие: «сделай/создай таблицу, документ, презентацию, план или отчёт» — новый файл, не вызывай doc_update; но «сделай/создай колонку, строку, лист, слайд, итог, заголовок, жирным» — правка, вызови doc_update. Если неясно — сначала ask_choice с «Новая таблица» / «Дополнить прошлую». При явной правке пришли id из doc_create/doc_get/doc_list. Два способа — " +
				"spec (kind + ВЕСЬ новый spec, не только изменённое поле — для docx/pptx и xlsx-таблиц ≤200 строк; проще всего сначала вызвать " +
				"doc_get, поправить нужное в полученном spec и прислать целиком обратно) или patch (только для xlsx, для больших таблиц — см. ниже). " +
				"Передай ровно один из них. title необязателен — пустой оставляет прежнее название. Ссылка на скачивание не меняется. " + docPatchDescription,
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{
					"id":{"type":"string"}, "kind":{"type":"string","enum":["xlsx","docx","pptx"]},
					"title":{"type":"string"}, "spec":{"type":"object"},
					"patch":{"type":"array","items":{"type":"object"}}}}`)},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				if err := requireDocumentAction(tc.userText, documentActionUpdate); err != nil {
					return nil, err
				}
				var p struct {
					ID, Kind, Title string
					Spec            json.RawMessage
					Patch           []docgen.XlsxPatchOp
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if len(p.Patch) > 0 {
					return a.docs.UpdatePatch(ctx, tc.handle, p.ID, p.Title, p.Patch)
				}
				if len(p.Spec) == 0 {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] need either spec (complete) or patch (list of operations)")
				}
				spec, err := buildDocSpec(p.Kind, p.Spec)
				if err != nil {
					return nil, err
				}
				return a.docs.Update(ctx, tc.handle, p.ID, p.Title, spec)
			},
		},
		{
			def: claude.Tool{Name: "doc_get", Description: "Получить метаданные и текущий spec документа по id — используй перед doc_update. " +
				"Для xlsx с большими листами (>20 строк) spec сокращённый: схема колонок, итоги, график, первые 20 строк и общее число строк " +
				"(row_count) на каждом листе, не все строки — чтобы поправить конкретную строку в таком листе, сначала найди её номер через " +
				"doc_find, потом правь через patch в doc_update, а не пересылкой всего spec.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				res, spec, err := a.docs.Get(tc.handle, p.ID)
				if err != nil {
					return nil, err
				}
				out := map[string]any{
					"id": res.ID, "kind": res.Kind, "title": res.Title, "filename": res.Filename,
					"url": res.URL, "summary": res.Summary, "expires_at": res.ExpiresAt,
				}
				switch spec.Kind {
				case docgen.Xlsx:
					out["spec"] = map[string]any{"sheets": docgen.AbbreviateXlsx(*spec.Xlsx)}
				case docgen.Docx:
					out["spec"] = spec.Docx
				case docgen.Pptx:
					out["spec"] = spec.Pptx
				}
				return out, nil
			},
		},
		{
			def: claude.Tool{Name: "doc_find", Description: "Найти строки в листе xlsx-документа перед правкой — верни до 20 совпадающих строк с их номерами " +
				"(номер строки — для update_cells/delete_rows/set_formula в doc_update, не считай его сам по сокращённому spec из doc_get). " +
				"query ищется без учёта регистра подстрокой в текстовых/датных колонках; в числовых (number/money_kzt/percent) — точным значением " +
				"(распарси query как число), не подстрокой. column необязателен — без него ищет по всем колонкам листа.",
				InputSchema: schema(`{"type":"object","required":["doc_id","sheet","query"],"properties":{
					"doc_id":{"type":"string"}, "sheet":{"type":"string"}, "query":{"type":"string"}, "column":{"type":"string"}}}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				var p struct {
					DocID  string `json:"doc_id"`
					Sheet  string
					Query  string
					Column string
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				return a.docs.Find(tc.handle, p.DocID, p.Sheet, p.Query, p.Column)
			},
		},
		{
			def: claude.Tool{Name: "doc_list", Description: "«Покажи мои документы» / «мои таблицы, презентации, файлы» — список своих документов: id, тип, название, ссылка, когда истекает (30 дней с создания/правки). Не my_data: тот — агрегированная сводка по всем категориям данных, не названия и ссылки документов.",
				InputSchema: schema(`{"type":"object"}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				return a.docs.List(tc.handle), nil
			},
		},
		{
			def: claude.Tool{Name: "doc_delete", Description: "Удалить свой документ навсегда по id.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if err := a.docs.Delete(tc.handle, p.ID); err != nil {
					return nil, err
				}
				return map[string]any{"ok": true}, nil
			},
		},
		{
			def: claude.Tool{Name: "doc_photos", Description: "Список недавно присланных человеком фото (id и когда пришло), доступных 24 часа — " +
				"используй id как photo_id для раскладки image в pptx.",
				InputSchema: schema(`{"type":"object"}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.docs == nil {
					return nil, errNoDocs
				}
				return a.docs.PendingPhotos(tc.handle), nil
			},
		},
	}
}

func buildDocSpec(kind string, raw json.RawMessage) (docgen.Spec, error) {
	switch docgen.Kind(kind) {
	case docgen.Xlsx:
		var s docgen.XlsxSpec
		if err := json.Unmarshal(raw, &s); err != nil {
			return docgen.Spec{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't parse xlsx spec: %w", err)
		}
		return docgen.Spec{Kind: docgen.Xlsx, Xlsx: &s}, nil
	case docgen.Docx:
		var s docgen.DocxSpec
		if err := json.Unmarshal(raw, &s); err != nil {
			return docgen.Spec{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't parse docx spec: %w", err)
		}
		return docgen.Spec{Kind: docgen.Docx, Docx: &s}, nil
	case docgen.Pptx:
		var s docgen.PptxSpec
		if err := json.Unmarshal(raw, &s); err != nil {
			return docgen.Spec{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't parse pptx spec: %w", err)
		}
		return docgen.Spec{Kind: docgen.Pptx, Pptx: &s}, nil
	default:
		return docgen.Spec{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] unknown document type %q: expected xlsx, docx, or pptx", kind)
	}
}
