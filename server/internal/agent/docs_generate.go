package agent

import (
	"context"
	"encoding/json"

	"github.com/rauan/ziz/internal/claude"
)

// GenerateRequest is doc_generate's parsed input — задача 30b: the main
// model passes only this, never spec content; internal/docgenai (via
// internal/app's DocsActions.Generate implementation) writes the actual
// text through a dedicated model call.
type GenerateRequest struct {
	Kind     string
	Topic    string
	Details  string
	Size     int
	Audience string
	Language string
}

const docGenerateDescription = `Создать документ, содержимое которого придумывает сама модель-генератор, а не ты —
используй это вместо doc_create, когда нужен ТЕКСТ/контент по теме, которого человек не присылал и который должен
написать сам генератор: презентация про Луну, отчёт об истории какого-то места, план тренировок на месяц со своими
упражнениями. НЕ для личных трекеров, шаблонов и планов-органайзеров без содержательного текста (таблица расходов,
бюджет поездки, список дел, план поездки по дням без готового маршрута) — это doc_create: у него своя заготовка для
нехватки данных (один вопрос или шаблон с примерами строк), придумывать за человека текст там не нужно. kind: xlsx, docx или pptx.
topic — тема документа, коротко. details — необязательные подробности/пожелания человека (стиль, что обязательно
включить). size — необязательно: число слайдов (pptx, по умолчанию 8), разделов (docx, по умолчанию 6) или строк-
примеров в таблице (xlsx, по умолчанию 10). audience — необязательно, для кого документ. language — ru, kk или en;
не указывай, если не уверена — код сам определит по языку темы. Это инструмент ТОЛЬКО для нового документа: объект
должен быть самим файлом — «сделай/создай таблицу, документ, презентацию, план или отчёт». «Сделай/создай колонку,
строку, лист, слайд, итог, заголовок, жирным» — правка прежнего файла через doc_update. Сам глагол действие не
определяет. Если неясно, сначала ask_choice с «Новая таблица» / «Дополнить прошлую». Генерация может занять
до минуты: сервер сам ровно один раз пришлёт прогресс, не пиши и не повторяй «Делаю …, это займёт минуту». Если в теме важны факты (история,
дата, наука, цифры) — код сам, при включённой настройке, проверит их через веб-поиск; сам не выдумывай факты в topic/
details сверх того, что сказал человек. Файл уже отправлен в чат отдельным сообщением-документом, как у doc_create —
не говори «прикрепляю», коротко подтверди и вставь url отдельной строкой как есть. Правки после генерации — через
doc_update (doc_get/doc_find подскажут текущее содержимое и номера строк).`

func docGenerateTool() tool {
	return tool{
		def: claude.Tool{Name: "doc_generate", Description: docGenerateDescription,
			InputSchema: schema(`{"type":"object","required":["kind","topic"],"properties":{
				"kind":{"type":"string","enum":["xlsx","docx","pptx"]},
				"topic":{"type":"string"},
				"details":{"type":"string"},
				"size":{"type":"integer"},
				"audience":{"type":"string"},
				"language":{"type":"string","enum":["ru","kk","en"]}}}`)},
		run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
			if a.docs == nil {
				return nil, errNoDocs
			}
			if err := requireDocumentAction(tc.userText, documentActionCreate); err != nil {
				return nil, err
			}
			var p struct {
				Kind, Topic, Details string
				Size                 int
				Audience, Language   string
			}
			if err := json.Unmarshal(in, &p); err != nil {
				return nil, err
			}
			return a.docs.Generate(ctx, tc.handle, GenerateRequest{
				Kind: p.Kind, Topic: p.Topic, Details: p.Details, Size: p.Size, Audience: p.Audience, Language: p.Language,
			})
		},
	}
}
