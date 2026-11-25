package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rauan/ziz/internal/claude"
)

var errNoPlatonus = errors.New("[internal note — do not quote, reply in the user's language] Platonus isn't connected (needs ZIZ_PLATONUS=on)")

// SetPlatonus makes the Platonus tools available only when the explicit
// feature flag is on. Personal only, same reasoning as govTools — exclude
// from groupToolDefs.
func (a *Agent) SetPlatonus(p PlatonusAccount) {
	a.platonus = p
	if a.platonusToolsRegistered {
		return
	}
	for _, t := range platonusTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.platonusToolsRegistered = true
}

func platonusTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "platonus_connect",
				Description: "Подключить Platonus (личный кабинет вуза — оценки, расписание) по ссылке на вход, email и паролю. " +
					"Перед вызовом убедись, что человек сам прислал все три значения в этом сообщении — не придумывай и не угадывай пароль. " +
					"Ziz проверит вход сразу и скажет, получилось или нет. Пароль хранится зашифрованно и используется только для последующих проверок Platonus.",
				InputSchema: schema(`{"type":"object","required":["url","email","password"],"properties":{
					"url":{"type":"string","description":"страница входа Platonus, например https://sdu.platonus.kz/login"},
					"email":{"type":"string"},
					"password":{"type":"string"}
				}}`),
			},
			run: runPlatonusConnect,
		},
		{
			def: claude.Tool{
				Name:        "platonus_status",
				Description: "Показать, что видно в Platonus на последней проверке (без нового входа). Если ещё не проверялся — скажи об этом и предложи подождать.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: runPlatonusStatus,
		},
		{
			def: claude.Tool{
				Name:        "platonus_disconnect",
				Description: "Отключить Platonus по просьбе человека («отключи Platonus», «удали пароль»).",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: runPlatonusDisconnect,
		},
	}
}

func personalPlatonus(a *Agent, tc toolCtx) error {
	if a.platonus == nil {
		return errNoPlatonus
	}
	if tc.group != nil {
		return errors.New("[internal note — do not quote, reply in the user's language] Platonus is available only in personal chat")
	}
	return nil
}

func runPlatonusConnect(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalPlatonus(a, tc); err != nil {
		return nil, err
	}
	var p struct{ URL, Email, Password string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	return a.platonus.Connect(ctx, tc.handle, p.URL, p.Email, p.Password)
}

func runPlatonusStatus(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
	if err := personalPlatonus(a, tc); err != nil {
		return nil, err
	}
	summary, ok := a.platonus.Status(tc.handle)
	if !ok {
		return map[string]any{"connected": false}, nil
	}
	return map[string]any{"connected": true, "summary": summary}, nil
}

func runPlatonusDisconnect(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
	if err := personalPlatonus(a, tc); err != nil {
		return nil, err
	}
	ok, err := a.platonus.Disconnect(tc.handle)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"disconnected": ok}, nil
}
