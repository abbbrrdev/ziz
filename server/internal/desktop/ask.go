package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// Ask is the quick path from the computer: the person holds the hotkey and
// says (or types) something, the app sends it with a screenshot and the name
// of the app in front. One look at the screen decides how to help:
//
//   - answer in words (read aloud);
//   - point_at: show where something is — a pointer flies to it (teaching);
//   - write_text: write text and paste it where the cursor is;
//   - do_on_computer: do it with the mouse and keyboard (the Runner);
//   - ask_ziz: anything that isn't about the screen (cinema, reminders…) —
//     only for computers linked to a chat account.

type AskRequest struct {
	Text       string `json:"text"`
	Screenshot string `json:"screenshot,omitempty"` // base64 JPEG/PNG
	App        string `json:"app,omitempty"`        // the app in front: «Safari», «Почта»
	Width      int    `json:"width,omitempty"`      // screenshot size in pixels
	Height     int    `json:"height,omitempty"`
	// ScreenWidth/ScreenHeight are the real display size in points (Mac:
	// NSScreen/SCDisplay points — what agent-desktop's own bounds use).
	// On a display wider than the screenshot's own cap (e.g. a 14"/16"
	// MacBook with a notch: ~1470/1512pt logical width vs the ≤1280px
	// screenshot), Width/Height are a *downscaled* copy of this same point
	// space — LocateByRef needs both to turn element bounds (full-resolution
	// points) into the screenshot-pixel coordinates Target.X/Y promises
	// (задача 45 — the teaching arrow landed in the wrong place on Retina).
	// Zero on an older client: LocateByRef then skips scaling, same as before.
	ScreenWidth  float64 `json:"screen_width,omitempty"`
	ScreenHeight float64 `json:"screen_height,omitempty"`
}

// Target is where the pointer should fly, in screenshot pixels.
type Target struct {
	X     int    `json:"x"`
	Y     int    `json:"y"`
	Label string `json:"label,omitempty"`
}

// Asker makes the quick decision (Model) and finds exact coordinates for
// pointing with the computer-use model (Grounder), which is far better at
// pixels than a general model.
type Asker struct {
	BaseURL  string
	Key      string
	Model    string
	Grounder string
	HTTP     *http.Client
}

func NewAsker(key, model, grounder string) *Asker {
	return &Asker{BaseURL: "https://api.openai.com/v1", Key: key, Model: model, Grounder: grounder,
		HTTP: &http.Client{Timeout: 90 * time.Second}}
}

const askInstructions = `Ты — Ziz, помощник на компьютере человека (%s). Ты видишь его экран (скриншот) и знаешь, какое приложение сейчас впереди.
Человек нажал горячую клавишу и сказал или написал просьбу. Реши, как лучше помочь, и сделай ровно одно:
- просто ответить словами — на вопросы «что это», «что значит», «как лучше»; 1–3 короткие фразы, их прочитают вслух;
- point_at — показать, где на экране нужная кнопка, поле или пункт меню: «где…», «как мне…», «куда нажать», «покажи». Объясни простыми словами, что там нажать. Сам не нажимай;
- write_text — написать и вставить ОДНУ короткую фразу/абзац ровно туда, где уже стоит курсор, без открытия/создания чего-либо: «ответь на письмо», «напиши сообщение», «перепиши вежливо», «переведи». Пиши от лица человека, в его стиле, готовый текст без кавычек и пояснений;
- do_on_computer — сделать самому мышью и клавиатурой, когда нужно что-то открыть, переключиться, создать, перейти, нажать или выполнить несколько шагов: «открой…», «запусти…», «создай…», «перейди…», «нажми…», «закрой…», «почини…», «заполни…», «напиши в <приложении/документе/письме>…», «сделай за меня». Любая просьба с явным глаголом действия над компьютером — это do_on_computer, даже если в конце она тоже про текст (например «открой Google Docs, создай документ и напиши туда отчёт» — это ОДНА задача do_on_computer, не write_text: нужно сначала открыть и создать, значит курсор ещё не на месте). Распознавание речи иногда путает названия приложений («Google Dogs» вместо «Google Docs», «вотсап» вместо «WhatsApp») — ориентируйся на смысл и глаголы действия, а не на точное звучание имени. Приложение впереди (например Claude, ChatGPT) — это только то, что сейчас видно на экране, а не адресат задачи: НИКОГДА не формулируй instruction как «напиши/вставь запрос и отправь его в Claude/ChatGPT/другой чат-бот или ассистент» — сам факт, что такой чат-бот открыт, не значит, что туда нужно переслать просьбу. Делай задачу сам (текст, документ, расчёт — что угодно), а не проси другой ИИ сделать это за тебя. Исключение — человек САМ явно попросил написать/спросить/отправить что-то именно в этом чат-боте («спроси у ChatGPT…», «напиши в Клод…»);%s
Если в просьбе не хватает данных (например, не названо что именно написать, или нужен город/дата) — задай один короткий уточняющий вопрос словами, а не выдумывай; не отвечай нейтральным текстом «вообще про погоду» вместо конкретного ответа.
Если выше есть «Недавний разговор» — это переписка на этом же компьютере за последние минуты. Если новая просьба — явный ответ на твой собственный недавний вопрос (например, одно слово «Астана» после твоего «какой город?») — объедини её с той исходной просьбой и выбери то же действие для неё целиком; не переспрашивай то же самое второй раз и не обрабатывай короткий ответ как отдельную самостоятельную просьбу.
Отвечай по-русски, если человек не говорит на другом языке.`

const askZizLine = `
- ask_ziz — всё, что не про экран: кино и билеты, напоминания, погода, курс, брони, звонки, «что ты обо мне знаешь». Передай просьбу как есть.`

func askTools(linked bool) []item {
	str := func(desc string) item { return item{"type": "string", "description": desc} }
	tool := func(name, desc string, props item, req ...string) item {
		return item{"type": "function", "name": name, "description": desc,
			"parameters": item{"type": "object", "properties": props, "required": req}}
	}
	tools := []item{
		tool("point_at", "Показать на экране, где нужный элемент; указатель долетит до него.",
			item{"target": str("что именно найти на скриншоте, чтобы можно было однозначно указать: «кнопка Отправить внизу письма»"),
				"explanation": str("что сказать человеку: где это и что сделать, 1–2 простые фразы")},
			"target", "explanation"),
		tool("write_text", "Вставить готовый текст туда, где стоит курсор в текущем приложении.",
			item{"text": str("готовый текст для вставки"), "note": str("очень коротко, что вставил: «Вставил ответ на письмо»")},
			"text"),
		tool("do_on_computer", "Сделать задачу самому мышью и клавиатурой.",
			item{"instruction": str("что сделать, подробно и однозначно")}, "instruction"),
	}
	if linked {
		tools = append(tools, tool("ask_ziz", "Передать просьбу всему Ziz (сервисы, память, напоминания).",
			item{"request": str("просьба как есть")}, "request"))
	}
	return tools
}

// assistantAppNames are chat apps/websites that answer with their own
// AI — a do_on_computer instruction must never direct the person's actual
// request INTO one of these (type it into the chat box, send it) unless
// the person's own words named that app themselves. The app in front is
// screen context for the classifier, never the task's delegate (задача 46
// доводка round 2 п.1) — a live test asked for a служебная записка with
// Claude's chat open, and the classifier typed the whole request into
// Claude's own reply box and sent it instead of doing the task itself.
var assistantAppNames = []string{"claude", "chatgpt", "chat gpt", "gemini", "copilot", "perplexity", "deepseek", "grok"}

func isAssistantAppName(app string) bool {
	lower := strings.ToLower(app)
	for _, a := range assistantAppNames {
		if strings.Contains(lower, a) {
			return true
		}
	}
	return false
}

// buildDoInstruction turns do_on_computer's own instruction into the
// Task's instruction (задача 46 доводка round 2):
//   - never delegate to another AI assistant the person didn't themselves
//     name — if the instruction names the active app and that app is a
//     known AI assistant, and the person's own words never named it
//     either, use the person's own original words instead;
//   - only carry recent history forward for a short, likely follow-up (an
//     answer to Ziz's own clarifying question) — a fresh, self-contained
//     request carries its own full meaning and must never be glued to
//     stale history, which is what let old instructions snowball into new
//     ones (п.2).
func buildDoInstruction(app, originalText, do, hist string) string {
	instr := do
	if isAssistantAppName(app) && strings.Contains(strings.ToLower(instr), strings.ToLower(app)) &&
		!strings.Contains(strings.ToLower(originalText), strings.ToLower(app)) {
		instr = originalText
	}
	if hist != "" && isLikelyFollowUp(originalText) {
		instr = hist + "\nЗадача сейчас: " + instr
	}
	return instr
}

// isLikelyFollowUp: a short reply (a handful of words) is probably an
// answer to Ziz's own clarifying question («какой город?» → «Астана»); a
// longer, self-contained request already carries its own full meaning.
func isLikelyFollowUp(text string) bool {
	return len(strings.Fields(text)) <= 6
}

// Decision is what the quick look decided.
type Decision struct {
	Say    string // text to show/say
	Point  string // what to point at (target description)
	Write  string // text to paste
	Do     string // instruction for the Runner
	AskZiz string // request for the whole Ziz
}

func (a *Asker) Decide(ctx context.Context, req AskRequest, os string, linked bool, history string) (Decision, error) {
	extra := ""
	if linked {
		extra = askZizLine
	}
	osName := map[string]string{"mac": "Mac", "windows": "Windows"}[os]
	text := fmt.Sprintf("Приложение впереди: %s\nПросьба: %s", cmpStr(req.App, "неизвестно"), req.Text)
	if history != "" {
		text = history + "\n" + text
	}
	content := []item{{"type": "input_text", "text": text}}
	if req.Screenshot != "" {
		content = append(content, item{"type": "input_image", "image_url": dataURL(req.Screenshot), "detail": "high"})
	}
	body := item{
		"model":        a.Model,
		"instructions": fmt.Sprintf(askInstructions, cmpStr(osName, "компьютер"), extra),
		"tools":        askTools(linked),
		"input":        []item{{"role": "user", "content": content}},
		"store":        false,
	}
	resp, err := a.post(ctx, body)
	if err != nil {
		return Decision{}, err
	}
	var d Decision
	var said []string
	for _, raw := range resp.Output {
		var it struct {
			Type, Name, Arguments string
			Content               []struct{ Type, Text string }
		}
		_ = json.Unmarshal(raw, &it)
		switch it.Type {
		case "message":
			for _, c := range it.Content {
				if t := strings.TrimSpace(c.Text); t != "" {
					said = append(said, t)
				}
			}
		case "function_call":
			var p struct{ Target, Explanation, Text, Note, Instruction, Request string }
			_ = json.Unmarshal([]byte(it.Arguments), &p)
			switch it.Name {
			case "point_at":
				d.Point, d.Say = p.Target, p.Explanation
			case "write_text":
				d.Write, d.Say = p.Text, cmpStr(p.Note, "Вставил текст")
			case "do_on_computer":
				d.Do = p.Instruction
			case "ask_ziz":
				d.AskZiz = cmpStr(p.Request, req.Text)
			}
		}
	}
	if d.Say == "" {
		d.Say = strings.Join(said, "\n")
	}
	if d.Say == "" && d.Point == "" && d.Write == "" && d.Do == "" && d.AskZiz == "" {
		return d, errors.New("модель ничего не ответила")
	}
	return d, nil
}

// LocateByRef finds the described target in a fresh agent-desktop snapshot
// (задача 44 п.4) and returns the center of its bounds in the same pixel
// space as req's own screenshot — no vision model involved. req.App narrows
// the snapshot to the app in front, same as the main AgentDesktopRunner
// loop. False means the device has no agent-desktop, the tree came back
// empty, or no element is a plausible match for target; callers fall back
// to the old screenshot-based Locate.
func (a *Asker) LocateByRef(ctx context.Context, dev Hands, req AskRequest, target string) (Target, bool) {
	args := []string{"-i", "--include-bounds"}
	if req.App != "" {
		args = append(args, "--app", req.App)
	}
	res, err := dev.Do(ctx, Job{Kind: "desk", Command: "snapshot", Args: args})
	if err != nil {
		return Target{}, false
	}
	env := ParseEnvelope(res.Envelope)
	snap, ok := parseSnapshot(env)
	if !ok {
		return Target{}, false
	}
	best, score := bestMatch(flatten(snap.Tree, 0), target)
	if score <= 0 || best.Bounds == nil {
		return Target{}, false
	}
	x, y := best.Bounds.Center()
	// best.Bounds is in full-resolution screen points; req.Width/Height is a
	// screenshot possibly downscaled from that same point space (задача 45) —
	// rescale so Target lands in the screenshot's own pixel coordinates,
	// matching what the client's Shot.toScreen expects.
	if req.ScreenWidth > 0 && req.ScreenHeight > 0 && req.Width > 0 && req.Height > 0 {
		x *= float64(req.Width) / req.ScreenWidth
		y *= float64(req.Height) / req.ScreenHeight
	}
	return Target{X: int(x), Y: int(y), Label: shortLabel(target)}, true
}

// bestMatch scores every element's name against target by shared words
// (case-insensitive) and returns the highest-scoring one. This is
// deliberately simple — not a model call — since a wrong-but-plausible
// match only misdirects a teaching pointer, never performs an action.
func bestMatch(elements []treeNode, target string) (treeNode, int) {
	targetWords := wordSet(target)
	var best treeNode
	bestScore := 0
	for _, n := range elements {
		score := len(targetWords.intersect(wordSet(n.Name)))
		if score > bestScore {
			best, bestScore = n, score
		}
	}
	return best, bestScore
}

type stringSet map[string]bool

func (s stringSet) intersect(other stringSet) stringSet {
	out := stringSet{}
	for w := range s {
		if other[w] {
			out[w] = true
		}
	}
	return out
}

func wordSet(s string) stringSet {
	out := stringSet{}
	for _, w := range strings.Fields(strings.ToLower(s)) {
		if len([]rune(w)) >= 3 { // skip stop-word-sized noise ("на", "the", …)
			out[w] = true
		}
	}
	return out
}

// Locate finds the element on the screenshot with the computer-use model:
// it is asked to hover over it, and the move coordinates are the answer.
func (a *Asker) Locate(ctx context.Context, screenshot, target string) (Target, bool) {
	if screenshot == "" || target == "" {
		return Target{}, false
	}
	body := item{
		"model": a.Grounder,
		"tools": []item{{"type": "computer"}},
		"input": []item{{"role": "user", "content": []item{
			{"type": "input_text", "text": "Наведи курсор мыши на: " + target + ". Только наведи (move), ничего не нажимай."},
			{"type": "input_image", "image_url": dataURL(screenshot), "detail": "original"},
		}}},
		"store": false,
	}
	resp, err := a.post(ctx, body)
	if err != nil {
		return Target{}, false
	}
	for _, raw := range resp.Output {
		var c computerCall
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		for _, act := range c.allActions() {
			if (act.X != 0 || act.Y != 0) && act.Type != "scroll" {
				return Target{X: act.X, Y: act.Y, Label: shortLabel(target)}, true
			}
		}
	}
	return Target{}, false
}

func (a *Asker) post(ctx context.Context, body item) (*response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/responses", bytes.NewReader(raw))
	if err != nil {
		return nil, redact.Secret(err, a.Key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Key)
	hresp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, redact.Secret(err, a.Key)
	}
	defer hresp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(hresp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var r response
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("openai: %s", hresp.Status)
	}
	if hresp.StatusCode != http.StatusOK {
		msg := hresp.Status
		if r.Error != nil {
			msg = r.Error.Message
		}
		return nil, errors.New("openai: " + msg)
	}
	return &r, nil
}

func dataURL(b64 string) string {
	if strings.HasPrefix(b64, "data:") {
		return b64
	}
	mime := "image/jpeg"
	if strings.HasPrefix(b64, "iVBOR") { // PNG magic in base64
		mime = "image/png"
	}
	return "data:" + mime + ";base64," + b64
}

func shortLabel(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}

func cmpStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// handleAsk runs one request from the computer in the background and sends
// the result back as an «answer» job (text, optional pointer, optional paste)
// or starts a computer task.
func (h *Hub) handleAsk(ctx context.Context, d Device, req AskRequest) {
	ctx, cancel := context.WithTimeout(WithDevice(context.WithoutCancel(ctx), d), 3*time.Minute)
	defer cancel()
	st := h.Status(d)
	hist := h.recentContext(d.ID)
	dec, err := h.Ask.Decide(ctx, req, st.OS, d.Linked() && h.Assistant != nil, hist)
	if err != nil {
		h.Log.Warn("desktop: ask", "device", d.Name, "err", err)
		h.Show(d.ID, "answer", "Не получилось: "+err.Error())
		return
	}
	h.Log.Info("desktop: ask", "device", d.Name, "text", req.Text, "app", req.App,
		"point", dec.Point, "write", len(dec.Write) > 0, "do", dec.Do != "", "ziz", dec.AskZiz != "")
	h.remember(d.ID, "Человек: "+req.Text)
	switch {
	case dec.Do != "":
		instr := buildDoInstruction(req.App, req.Text, dec.Do, hist)
		// История никогда не хранит instruction/план (задача 46 доводка
		// round 2 п.2) — только исходные слова человека (уже
		// запомнены выше) и короткие ответы, показанные в острове; у
		// задачи do_on_computer такого ответа пока нет (он придёт при
		// завершении — Start сам запомнит result), так что здесь больше
		// нечего запоминать.
		if err := h.Start(ctx, Task{Device: d, Instruction: instr, RawText: req.Text}); err != nil {
			h.Show(d.ID, "answer", err.Error())
		}
	case dec.AskZiz != "":
		reply, err := h.Assistant(ctx, d, dec.AskZiz)
		if err != nil {
			reply = "Не получилось: " + err.Error()
		}
		h.remember(d.ID, "Ziz: "+reply)
		h.Show(d.ID, "answer", reply)
	case dec.Write != "":
		h.remember(d.ID, "Ziz: вставил — "+dec.Write)
		h.send(d.ID, Job{Kind: "answer", Text: dec.Say, Paste: dec.Write})
	case dec.Point != "":
		j := Job{Kind: "answer", Text: dec.Say}
		if t, ok := h.Ask.LocateByRef(ctx, deviceRef{h, d.ID}, req, dec.Point); ok {
			j.Point = &t
		} else if t, ok := h.Ask.Locate(ctx, req.Screenshot, dec.Point); ok {
			j.Point = &t
		}
		h.remember(d.ID, "Ziz: показал — "+dec.Point)
		h.send(d.ID, j)
	default:
		h.remember(d.ID, "Ziz: "+dec.Say)
		h.Show(d.ID, "answer", dec.Say)
	}
}
