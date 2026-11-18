package desktop

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

func schema(s string) json.RawMessage { return json.RawMessage(s) }

// agentDesktopTools mirrors agent-desktop's own commands (задача 44 п.3):
// snapshot, find, click, type, set_value, select, toggle, scroll, press,
// launch, focus_window, wait, screenshot.
func agentDesktopTools() []claude.Tool {
	return []claude.Tool{
		{Name: "snapshot", Description: "Снимок дерева интерактивных элементов текущего (или указанного) приложения.",
			InputSchema: schema(`{"type":"object","properties":{"app":{"type":"string","description":"имя приложения, если не текущее"}}}`)},
		{Name: "find", Description: "Найти элемент по роли/тексту/имени/значению без полного снимка.",
			InputSchema: schema(`{"type":"object","properties":{"app":{"type":"string"},"role":{"type":"string"},"text":{"type":"string"},"name":{"type":"string"},"value":{"type":"string"}}}`)},
		{Name: "click", Description: "Нажать на элемент по ref из последнего снимка.",
			InputSchema: schema(`{"type":"object","required":["ref"],"properties":{"ref":{"type":"string","description":"ref вида @snapshotid:eN из снимка"}}}`)},
		{Name: "type", Description: "Напечатать текст в элемент по ref.",
			InputSchema: schema(`{"type":"object","required":["ref","text"],"properties":{"ref":{"type":"string"},"text":{"type":"string"}}}`)},
		{Name: "set_value", Description: "Установить значение поля по ref напрямую (без печати по символам).",
			InputSchema: schema(`{"type":"object","required":["ref","value"],"properties":{"ref":{"type":"string"},"value":{"type":"string"}}}`)},
		{Name: "select", Description: "Выбрать элемент (пункт списка, вкладку) по ref.",
			InputSchema: schema(`{"type":"object","required":["ref"],"properties":{"ref":{"type":"string"}}}`)},
		{Name: "toggle", Description: "Переключить состояние (чекбокс, свитч) по ref.",
			InputSchema: schema(`{"type":"object","required":["ref"],"properties":{"ref":{"type":"string"}}}`)},
		{Name: "scroll", Description: "Прокрутить элемент по ref в направлении.",
			InputSchema: schema(`{"type":"object","required":["ref","direction"],"properties":{"ref":{"type":"string"},"direction":{"type":"string","enum":["up","down","left","right"]},"distance":{"type":"integer"}}}`)},
		{Name: "press", Description: "Нажать клавишу или сочетание клавиш.",
			InputSchema: schema(`{"type":"object","required":["key"],"properties":{"key":{"type":"string","description":"например Return, Escape, Tab"},"app":{"type":"string"},"modifiers":{"type":"string","description":"например cmd+shift"}}}`)},
		{Name: "launch", Description: "Запустить приложение.",
			InputSchema: schema(`{"type":"object","required":["app"],"properties":{"app":{"type":"string"}}}`)},
		{Name: "focus_window", Description: "Сделать окно приложения активным (поднять наверх).",
			InputSchema: schema(`{"type":"object","required":["app"],"properties":{"app":{"type":"string"}}}`)},
		{Name: "wait", Description: "Подождать условие: появление элемента по ref или общее условие интерфейса.",
			InputSchema: schema(`{"type":"object","properties":{"ref":{"type":"string"},"predicate":{"type":"string"},"timeout_ms":{"type":"integer"}}}`)},
		{Name: "screenshot", Description: "Сделать скриншот текущего экрана — только если дерево элементов не помогает (игра, canvas, удалённый стол).",
			InputSchema: schema(`{"type":"object","properties":{}}`)},
		// paste и open_url (задача "desktop ux round 2", п.4/7) не идут
		// через agent-desktop CLI — клиент выполняет их сам, в обход
		// дерева доступности, когда печать по символам или адресная
		// строка ненадёжны.
		{Name: "paste", Description: "Вставить длинный готовый текст через буфер обмена вместо печати по символам — обязательно для длинных текстов (абзацы и больше) и для редакторов, рисующих документ на canvas без обычного текстового поля (например Google Docs). Сначала кликни по области документа/поля (click по ref), затем вызови paste.",
			InputSchema: schema(`{"type":"object","required":["text"],"properties":{"text":{"type":"string","description":"готовый текст для вставки целиком, как есть"}}}`)},
		{Name: "open_url", Description: "Перейти по веб-адресу — открывает его в браузере человека по умолчанию. Всегда используй этот инструмент для перехода по адресу вместо печати в адресную строку.",
			InputSchema: schema(`{"type":"object","required":["url"],"properties":{"url":{"type":"string","description":"полный http(s)-адрес"}}}`)},
	}
}

// deskCommand turns one tool call into an agent-desktop CLI invocation:
// the subcommand, its positional/flag args, sensitive text that must travel
// via --stdin rather than argv, and the target ref (for the dangerous-
// element check), if any.
func deskCommand(name string, input json.RawMessage) (cmd string, args []string, stdin string, ref string, err error) {
	var p struct {
		App, Role, Text, Name, Value   string
		Ref, Direction, Key, Modifiers string
		Distance, TimeoutMs            int
		Predicate                      string
	}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &p); err != nil {
			return "", nil, "", "", fmt.Errorf("bad arguments: %w", err)
		}
	}
	switch name {
	case "snapshot":
		args = []string{"-i"}
		if p.App != "" {
			args = append(args, "--app", p.App)
		}
		return "snapshot", args, "", "", nil
	case "find":
		if p.App != "" {
			args = append(args, "--app", p.App)
		}
		for flag, v := range map[string]string{"--role": p.Role, "--text": p.Text, "--name": p.Name, "--value": p.Value} {
			if v != "" {
				args = append(args, flag, v)
			}
		}
		return "find", args, "", "", nil
	case "click":
		if p.Ref == "" {
			return "", nil, "", "", errors.New("ref is required")
		}
		return "click", []string{p.Ref}, "", p.Ref, nil
	case "type":
		if p.Ref == "" {
			return "", nil, "", "", errors.New("ref is required")
		}
		return "type", []string{p.Ref, "--stdin"}, p.Text, p.Ref, nil
	case "set_value":
		if p.Ref == "" {
			return "", nil, "", "", errors.New("ref is required")
		}
		return "set-value", []string{p.Ref, "--stdin"}, p.Value, p.Ref, nil
	case "select":
		if p.Ref == "" {
			return "", nil, "", "", errors.New("ref is required")
		}
		return "select", []string{p.Ref}, "", p.Ref, nil
	case "toggle":
		if p.Ref == "" {
			return "", nil, "", "", errors.New("ref is required")
		}
		return "toggle", []string{p.Ref}, "", p.Ref, nil
	case "scroll":
		if p.Ref == "" || p.Direction == "" {
			return "", nil, "", "", errors.New("ref and direction are required")
		}
		args = []string{p.Ref, "--direction", p.Direction}
		if p.Distance > 0 {
			args = append(args, "--distance", strconv.Itoa(p.Distance))
		}
		return "scroll", args, "", p.Ref, nil
	case "press":
		if p.Key == "" {
			return "", nil, "", "", errors.New("key is required")
		}
		args = []string{p.Key}
		if p.App != "" {
			args = append(args, "--app", p.App)
		}
		if p.Modifiers != "" {
			args = append(args, "--modifiers", p.Modifiers)
		}
		return "press", args, "", "", nil
	case "launch":
		if p.App == "" {
			return "", nil, "", "", errors.New("app is required")
		}
		return "launch", []string{p.App}, "", "", nil
	case "focus_window":
		if p.App == "" {
			return "", nil, "", "", errors.New("app is required")
		}
		return "focus-window", []string{"--app", p.App}, "", "", nil
	case "wait":
		if p.Ref != "" {
			args = append(args, "--element", p.Ref)
		}
		if p.Predicate != "" {
			args = append(args, "--predicate", p.Predicate)
		}
		if p.TimeoutMs > 0 {
			args = append(args, "--timeout", strconv.Itoa(p.TimeoutMs))
		}
		return "wait", args, "", "", nil
	case "screenshot":
		return "screenshot", nil, "", "", nil
	default:
		return "", nil, "", "", fmt.Errorf("unknown tool %q", name)
	}
}

// summarize renders one command's envelope as the text the model sees in
// the tool_result: for "screenshot" the image travels separately (the
// caller attaches it to the message); for "find" the raw (sanitized) match
// data; for everything else — including "snapshot" itself — the current
// element list. Element text is sanitized against prompt injection here —
// the single place accessibility-tree text reaches the model.
func summarize(cmd string, env Envelope, snap deskSnapshot) string {
	var b strings.Builder
	if env.Error != nil {
		fmt.Fprintf(&b, "ошибка %s: %s", env.Error.Code, sanitizeText(env.Error.Message))
	} else {
		fmt.Fprintf(&b, "%s: ok", cmd)
	}
	switch cmd {
	case "screenshot":
		// the image itself is attached to the message separately.
	case "find":
		if env.Error == nil && len(env.Data) > 0 {
			b.WriteString("\n\n")
			b.WriteString(sanitizeText(truncate(string(env.Data), 1200)))
		}
	default:
		b.WriteString("\n\n")
		b.WriteString(snapshotText(snap))
	}
	return b.String()
}

// snapshotText renders the flattened, sanitized element list the model
// reasons over — its only view of the screen outside the screenshot fallback.
func snapshotText(snap deskSnapshot) string {
	if snap.empty() {
		return "Дерево элементов пусто — приложено изображение экрана."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Приложение: %s. Элементов: %d.\n", sanitizeText(snap.app), len(snap.elements))
	for _, n := range snap.elements {
		name := truncate(sanitizeText(n.Name), 80)
		value := truncate(sanitizeText(n.Value), 40)
		fmt.Fprintf(&b, "- %s [%s] %q", n.RefID, n.Role, name)
		if value != "" {
			fmt.Fprintf(&b, " value=%q", value)
		}
		if len(n.AvailableActions) > 0 {
			fmt.Fprintf(&b, " actions=%v", n.AvailableActions)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

type screenshotData struct {
	ImageBase64 string `json:"image_base64"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
}

// screenshotBlock turns a screenshot envelope into an image content block.
// A failed or unparsable envelope becomes a short text block instead of a
// block with empty/garbage image data.
func screenshotBlock(env Envelope) claude.Block {
	if env.Error != nil {
		return claude.Block{Type: "text", Text: "скриншот не получен: " + sanitizeText(env.Error.Message)}
	}
	var d screenshotData
	if json.Unmarshal(env.Data, &d) != nil || d.ImageBase64 == "" {
		return claude.Block{Type: "text", Text: "скриншот не получен"}
	}
	if _, err := base64.StdEncoding.DecodeString(d.ImageBase64); err != nil {
		return claude.Block{Type: "text", Text: "скриншот повреждён"}
	}
	return claude.Block{Type: "image", Source: &claude.ImageSource{Type: "base64", MediaType: "image/png", Data: d.ImageBase64}}
}
