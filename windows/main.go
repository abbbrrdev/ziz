//go:build windows

// Ziz for Windows. No window: an icon in the tray, Ctrl+Alt+Space anywhere —
// the bar at the top of the screen takes a typed request while the orb next
// to the cursor listens for a spoken one, and Ziz does the task with the
// mouse and keyboard. For people who find hotkeys hard there is a big
// «🎤 Помоги» button (tray menu, F9).
//
// Not linked: only computer control. Linked to Telegram/WhatsApp (tray →
// «Связать…», then send «связать 123456» to Ziz): the whole Ziz plus this PC.
//
// The server address is built in (make windows); it starts with Windows.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// defaultServer is set at build time: -ldflags "-X main.defaultServer=http://…:8788"
var defaultServer = ""

// wire types — the same JSON as internal/desktop on the server

type Job struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`

	// desk (задача 44): one agent-desktop CLI command. Command is the
	// subcommand ("click", "set-value", …), Args are its positional/flag
	// arguments in order. Stdin, when non-empty, must be piped to the
	// agent-desktop subprocess's own stdin (its --stdin flag) rather than
	// appended to Args — never put sensitive text where another local
	// process could read it from this process's argv.
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	Stdin   string   `json:"stdin,omitempty"`

	// paste (задача "desktop ux round 2" п.4): a long ready text to insert
	// via the clipboard (Ctrl+V) instead of typing it character by character.
	Paste string `json:"paste,omitempty"`
	// url (п.7): open this address with the system's default browser
	// instead of typing it into an address bar.
	URL string `json:"url,omitempty"`

	// read_file | write_file (задача 46, документы по образцу): fuzzy-find
	// a named file in ~/Desktop, ~/Documents, ~/Downloads only, or save
	// bytes there — see fileaccess.go for the matching rules.
	FileQuery string `json:"file_query,omitempty"` // read_file: name to find
	FileName  string `json:"file_name,omitempty"`  // write_file: name to save as
	FileData  string `json:"file_data,omitempty"`  // write_file: base64 bytes to save
}

// FileCandidate is one fuzzy-match candidate read_file found when the name
// wasn't unique.
type FileCandidate struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Result struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`

	// desk: the agent-desktop JSON envelope, exactly as the subprocess
	// printed it — this client never parses or edits it.
	Envelope json.RawMessage `json:"envelope,omitempty"`

	// read_file (задача 46): exactly one match → FileData (base64) +
	// FileMime/FileName; several plausible matches → FileCandidates, so
	// the server can ask which one instead of guessing. write_file just
	// echoes FileName back on success.
	FileName       string          `json:"file_name,omitempty"`
	FileMime       string          `json:"file_mime,omitempty"`
	FileData       string          `json:"file_data,omitempty"`
	FileCandidates []FileCandidate `json:"file_candidates,omitempty"`
}

type config struct {
	Server     string `json:"server"`
	Token      string `json:"token"`
	Name       string `json:"name,omitempty"`
	HelpButton bool   `json:"help_button,omitempty"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "Ziz", "config.json")
}

func loadConfig() config {
	var c config
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.Server == "" {
		c.Server = defaultServer
	}
	return c
}

func saveConfig(c config) {
	b, _ := json.MarshalIndent(c, "", "  ")
	_ = os.MkdirAll(filepath.Dir(configPath()), 0o700)
	_ = os.WriteFile(configPath(), b, 0o600)
}

func autostart() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "Ziz", "/t", "REG_SZ", "/d", `"`+exe+`"`, "/f")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

// ---- server ----

var errUnauthorized = errors.New("сервер не узнал этот компьютер")

type client struct {
	cfg  *config
	http *http.Client
}

func (c *client) post(path string, body io.Reader, ctype string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(c.cfg.Server, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		return nil, errUnauthorized
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNoContent {
		defer resp.Body.Close()
		var e struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return nil, errors.New(e.Error)
	}
	return resp, nil
}

func (c *client) call(path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	resp, err := c.post(path, body, "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// ---- app state ----

var (
	cfg    config
	cl     *client
	rec    recorder
	busy   atomic.Bool
	linked atomic.Bool
)

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "server" { // ZizDesktop.exe server http://…:8788
		c := loadConfig()
		c.Server, c.Token = strings.TrimRight(os.Args[2], "/"), ""
		saveConfig(c)
	}
	if len(os.Args) >= 3 && os.Args[1] == "connect" { // a code from `ziz device add`: http://…:8788#token
		server, token, ok := strings.Cut(strings.TrimSpace(os.Args[2]), "#")
		if !ok || len(token) < 16 {
			messageBox("Ziz", "Код выглядит так: http://адрес:8788#длинный-токен")
			os.Exit(1)
		}
		c := loadConfig()
		c.Server, c.Token = strings.TrimRight(server, "/"), token
		saveConfig(c)
	}
	cfg = loadConfig()
	if cfg.Server == "" {
		messageBox("Ziz", "Не задан адрес сервера Ziz.\nЗапустите: Ziz.exe server http://адрес:8788")
		os.Exit(1)
	}
	if r, _, _ := pSetProcessDpiAwarenessContext.Call(^uintptr(3)); r == 0 { // PER_MONITOR_AWARE_V2
		pSetProcessDPIAware.Call()
	}
	autostart()
	cl = &client{cfg: &cfg, http: &http.Client{Timeout: 60 * time.Second}}
	rec.onLevel = setLevel
	rec.onSilent = func() { finishVoice() }
	setHelpButton(cfg.HelpButton)
	setTray("Подключаюсь…", false)
	go connect()
	runUI(uiCallbacks{
		hotkey:    summon,
		helpPress: helpPress,
		submit:    submit,
		typing:    typingStarted,
		cancel:    cancel,
		menu:      menu,
	})
}

func connect() {
	for cfg.Token == "" {
		host, _ := os.Hostname()
		var out struct{ Token, Name string }
		if err := cl.call("/desktop/register", map[string]string{"name": host, "os": "windows"}, &out); err != nil || out.Token == "" {
			setTray("⚠️ Сервер Ziz недоступен", false)
			time.Sleep(10 * time.Second)
			continue
		}
		cfg.Token, cfg.Name = out.Token, out.Name
		saveConfig(cfg)
	}
	refreshMe()
	pollLoop()
}

func refreshMe() {
	var me struct {
		Name    string
		Linked  bool
		Helpers int
	}
	if err := cl.call("/desktop/me", nil, &me); err != nil {
		return
	}
	linked.Store(me.Linked)
	if me.Linked {
		setTray("✅ "+me.Name+" — связан с твоим Ziz", true)
	} else {
		setTray("✅ "+me.Name+" — только управление компьютером", false)
	}
}

func pollLoop() {
	host, _ := os.Hostname()
	pollURL := "/desktop/poll?os=windows&device=" + url.QueryEscape(host)
	// agent_desktop (задача 44/45): report once at startup whether this
	// computer can run agent-desktop commands at all — agent-desktop is the
	// only engine the server will use; empty means the server just answers
	// "обновите Ziz" instead of trying to drive this computer blind.
	if v := agentDesktopVersion(); v != "" {
		pollURL += "&agent_desktop=" + url.QueryEscape(v)
	}
	for {
		resp, err := cl.post(pollURL, nil, "")
		if errors.Is(err, errUnauthorized) { // removed on the server: register again
			cfg.Token = ""
			saveConfig(cfg)
			connect()
			return
		}
		if err != nil {
			setTray("⚠️ Нет связи с сервером Ziz", linked.Load())
			time.Sleep(5 * time.Second)
			refreshMe()
			continue
		}
		if resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			continue
		}
		var j Job
		err = json.NewDecoder(resp.Body).Decode(&j)
		resp.Body.Close()
		if err == nil {
			handle(j)
		}
	}
}

// ---- requests from the person ----

// summon: Ctrl+Alt+Space — open the bar and listen; again — close (or stop a task).
func summon() {
	if cfg.Token == "" {
		showAnswer("Ziz ещё не подключился к серверу", "", 5*time.Second)
		return
	}
	if busy.Load() {
		stopTask("хоткей")
		return
	}
	if barOpen() == barInput {
		cancel()
		return
	}
	listening := rec.start() == nil
	showInput(listening)
	if !listening {
		setHint("микрофона нет — напишите и нажмите Enter")
	}
}

// helpPress: the big button — speak, press again to send; while working — stop.
func helpPress() {
	switch {
	case busy.Load():
		stopTask("кнопка")
	case rec.recording():
		finishVoice()
	default:
		if err := rec.start(); err != nil {
			fail(err.Error())
			return
		}
		setButton(stateListening)
		showInput(true)
	}
}

func typingStarted() {
	if rec.recording() {
		_, _ = rec.finish() // they'd rather type: drop the recording
		stopListeningUI()
	}
}

func finishVoice() {
	if !rec.recording() {
		return
	}
	stopListeningUI()
	audio, err := rec.finish()
	if err != nil {
		if barOpen() == barInput {
			setHint(err.Error())
		} else {
			fail(err.Error())
		}
		return
	}
	showWorking("Слушаю, что вы сказали…")
	resp, err := cl.post("/desktop/voice", bytes.NewReader(audio), "audio/wav")
	if err != nil {
		fail(err.Error())
		return
	}
	var out struct{ Text string }
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	showWorking("«" + out.Text + "»")
}

func submit(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if rec.recording() {
		_, _ = rec.finish()
	}
	if linked.Load() {
		showWorking("Думаю…")
	} else {
		showWorking("Принял: " + text)
	}
	if err := cl.call("/desktop/task", map[string]string{"text": text}, nil); err != nil {
		fail(err.Error())
	}
}

func cancel() {
	if rec.recording() {
		_, _ = rec.finish()
	}
	setButton(stateIdle)
	hideBar()
}

// source (задача "desktop ux round 2" п.5) travels to the server as
// reason=stopped:<source> on "desktop: task done".
func stopTask(source string) {
	showWorking("Останавливаю…")
	_ = cl.call("/desktop/stop", map[string]string{"source": source}, nil)
}

func fail(text string) {
	setButton(stateIdle)
	showAnswer(text, "", 8*time.Second)
}

func menu(id int) {
	switch id {
	case menuAsk:
		summon()
	case menuStop:
		if busy.Load() {
			stopTask("меню")
		}
	case menuLink:
		var out struct{ Code string }
		if err := cl.call("/desktop/link-code", nil, &out); err != nil {
			fail(err.Error())
			return
		}
		showAnswer("Напишите Ziz в Telegram или WhatsApp:  связать "+out.Code,
			"это ваш компьютер · «помогать "+out.Code+"» — если вы помогаете человеку за ним · код живёт 10 минут", 2*time.Minute)
	case menuUnlink:
		_ = cl.call("/desktop/unlink", nil, nil)
		refreshMe()
		showAnswer("Отвязал. Теперь здесь только управление компьютером.", "", 6*time.Second)
	case menuHelpButton:
		cfg.HelpButton = !cfg.HelpButton
		saveConfig(cfg)
		setHelpButton(cfg.HelpButton)
	case menuAbout:
		v := agentDesktopVersion()
		if v == "" {
			v = "не найден на этом компьютере"
		}
		messageBox("Ziz для Windows", "Управляет компьютером через agent-desktop "+
			"(github.com/vercel-labs/agent-desktop, Apache License 2.0).\nВерсия agent-desktop: "+v)
	}
}

// ---- jobs from the server ----

func handle(j Job) {
	switch j.Kind {
	case "confirm":
		r, _, _ := pMessageBoxW.Call(0, ptr(j.Text+"\n\nПродолжить?"), ptr("Ziz спрашивает"), 0x4|0x20|0x40000) // YESNO|QUESTION|TOPMOST
		_ = cl.call("/desktop/result", Result{ID: j.ID, OK: r == 6}, nil)                                       // IDYES
	case "say":
		busy.Store(true)
		setButton(stateWorking)
		showWorking(j.Text)
	case "answer":
		showAnswer(j.Text, "", 14*time.Second)
	case "done":
		busy.Store(false)
		showAnswer(j.Text, "", 10*time.Second)
	case "linked":
		refreshMe()
		if linked.Load() {
			showAnswer("Готово! Теперь Ctrl+Alt+Space — это весь Ziz: кино, напоминания и этот компьютер.", "", 8*time.Second)
		} else {
			showAnswer("Готово! Теперь вам могут помогать из чата.", "", 8*time.Second)
		}
	case "desk":
		// задача 44: run one agent-desktop command and send its JSON
		// envelope back exactly as printed — this client never parses it.
		envelope, err := runAgentDesktop(j.Command, j.Args, j.Stdin)
		res := Result{ID: j.ID, OK: err == nil, Envelope: envelope}
		if err != nil {
			res.Error = err.Error()
		}
		_ = cl.call("/desktop/result", res, nil)
	case "read_file":
		// задача 46 (документы по образцу): fuzzy-find a named file in
		// ~/Desktop, ~/Documents, ~/Downloads only — never its contents.
		res := runReadFile(j.FileQuery)
		res.ID = j.ID
		_ = cl.call("/desktop/result", res, nil)
	case "write_file":
		// задача 46: save the generated document to ~/Desktop when Google
		// Docs isn't connected.
		res := runWriteFile(j.FileName, j.FileData)
		res.ID = j.ID
		_ = cl.call("/desktop/result", res, nil)
	case "paste":
		// задача "desktop ux round 2" п.4
		err := runPaste(j.Paste)
		res := Result{ID: j.ID, OK: err == nil}
		if err != nil {
			res.Error = err.Error()
		}
		_ = cl.call("/desktop/result", res, nil)
	case "open_url":
		// задача "desktop ux round 2" п.7
		err := openURL(j.URL)
		res := Result{ID: j.ID, OK: err == nil}
		if err != nil {
			res.Error = err.Error()
		}
		_ = cl.call("/desktop/result", res, nil)
	default:
		fmt.Fprintln(os.Stderr, "unknown job", j.Kind)
	}
}
