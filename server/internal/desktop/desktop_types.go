package desktop

import "encoding/json"

// Job is what a computer should do next.
type Job struct {
	ID                         string   `json:"id"`
	Kind                       string   `json:"kind"` // step | screenshot | confirm | say | answer | linked | done | exec | push | desk | paste | open_url | read_file | write_file
	Actions                    []Action `json:"actions,omitempty"`
	Text                       string   `json:"text,omitempty"`               // status line / question / phrase to speak / final answer
	Point                      *Target  `json:"point,omitempty"`              // answer: fly the pointer here (screenshot pixels of the ask)
	Paste                      string   `json:"paste,omitempty"`              // answer: paste this where the cursor is
	AllowTicketonLoginCheckout bool     `json:"-"`                            // scoped Ticketon login route; card and gateway checks remain active
	AllowIrreversible          bool     `json:"allow_irreversible,omitempty"` // one approved booking action; never bypasses payment protection

	// exec | push (internal/codeagent, задача 28): run a coding agent's CLI
	// in Dir on a throwaway Branch, or push an already-run Branch.
	Dir    string `json:"dir,omitempty"`
	Agent  string `json:"agent,omitempty"` // codex | claude | cursor
	Branch string `json:"branch,omitempty"`

	// desk (задача 44): run one agent-desktop CLI command. Command is the
	// subcommand (e.g. "click", "set-value"); Args are its positional/flag
	// arguments, in order. Stdin — when non-empty — must be piped to the
	// agent-desktop subprocess's own stdin (its --stdin flag) rather than
	// appended to Args, so a password or any other sensitive text typed or
	// set never sits in that process's argv, where any other local process
	// could read it (e.g. via `ps`).
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	Stdin   string   `json:"stdin,omitempty"`
	// Thought (задача 46): the model's own one-line Russian explanation of
	// what it sees and why it's about to do this step — travels alongside a
	// desk Job purely for logging/visibility on the client (Console/Terminal);
	// the client never acts on it. Older clients that don't know this field
	// simply ignore it (additive JSON field).
	Thought string `json:"thought,omitempty"`

	// open_url: open this address in the system's default browser
	// (NSWorkspace.shared.open on Mac, ShellExecute on Windows) rather than
	// typing it into a browser's address bar — set-value there doesn't focus
	// the field and typing needs Enter afterward, both unreliable through
	// agent-desktop (живой тест, "desktop ux round 2" п.7).
	URL string `json:"url,omitempty"`

	// read_file | write_file (задача 46, документы по образцу): the client
	// fuzzy-finds a file by name in a short allowlist of folders (~/Desktop,
	// ~/Documents, ~/Downloads only) and returns its bytes, or saves bytes
	// there — see files.go for the matching rules both clients share.
	FileQuery string `json:"file_query,omitempty"` // read_file: name to find
	FileName  string `json:"file_name,omitempty"`  // write_file: name to save as
	FileData  string `json:"file_data,omitempty"`  // write_file: base64 bytes to save
}

// Action mirrors the Responses API computer actions.
type Action struct {
	Type    string   `json:"type"` // click | double_click | drag | move | scroll | keypress | type | wait | screenshot
	X       int      `json:"x,omitempty"`
	Y       int      `json:"y,omitempty"`
	Button  string   `json:"button,omitempty"`
	Text    string   `json:"text,omitempty"`
	Keys    []string `json:"keys,omitempty"`
	ScrollX int      `json:"scroll_x,omitempty"`
	ScrollY int      `json:"scroll_y,omitempty"`
	Path    []Point  `json:"path,omitempty"`
}

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Result is a computer's answer to a job.
type Result struct {
	ID         string `json:"id"`
	Screenshot string `json:"screenshot,omitempty"` // base64 PNG
	OK         bool   `json:"ok"`                   // for confirm
	Error      string `json:"error,omitempty"`

	// desk (задача 44): the agent-desktop JSON envelope, exactly as the
	// subprocess printed it — the client never parses or edits it, so a
	// protocol change on agent-desktop's side never needs a client update.
	Envelope json.RawMessage `json:"envelope,omitempty"`

	// read_file (задача 46): exactly one match → FileData (base64) +
	// FileMime/FileName; several plausible matches → FileCandidates, so the
	// server can ask which one instead of guessing.
	FileName       string          `json:"file_name,omitempty"`
	FileMime       string          `json:"file_mime,omitempty"`
	FileData       string          `json:"file_data,omitempty"` // base64
	FileCandidates []FileCandidate `json:"file_candidates,omitempty"`

	// exec | push (задача 28): Diff is `git diff --stat` after the CLI ran;
	// Remote is `git remote get-url origin`, to find owner/repo for the PR.
	Diff   string `json:"diff,omitempty"`
	Remote string `json:"remote,omitempty"`
	// exec only: the device refused to commit (looked like a secret, too
	// large, or the agent touched a branch/ref it shouldn't have) — Reasons
	// says why; Diff/Remote are empty.
	Blocked bool     `json:"blocked,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
}

// Info describes a computer to the runner.
type Info struct {
	Name string
	OS   string // mac | windows
	// AgentDesktop reports whether the client reported an agent-desktop
	// version on its last poll (задача 44) — DispatchRunner (задача 45)
	// refuses with a friendly message instead of running anything when
	// this is false.
	AgentDesktop bool
	// Owner (задача "desktop ux round 3" п.1) is the chat handle content
	// preparation should run as — the task's Helper, or the device's own
	// Owner for a voice/ask request at the computer itself. Empty when
	// neither is known (a standalone, unlinked device) — ContentPreparer
	// implementations should treat that as "can't prepare content".
	Owner string
	// RawText (задача 46 доводка round 2 п.3) is the person's own original
	// wording — before any history-gluing or GUI-instruction rewriting.
	// TemplateDocRunner classifies on this, never on Instruction, because
	// Instruction may already carry stale history or a rewritten plan that
	// no longer resembles what the person actually asked for. Falls back
	// to Instruction in Start when a caller has nothing better (it's
	// already about as "raw" as it gets for those paths).
	RawText string
}

// Task says where a task came from: Helper is the chat handle that asked
// from a chat (empty when the person at the computer asked).
type Task struct {
	Device      Device
	Instruction string
	// RawText is the person's own original wording, set only by callers
	// that actually have it (ask.go's do_on_computer branch, the plain
	// /desktop/task text path) — never written to device history by Start
	// itself (see Start) and threaded into Info.RawText for classification.
	RawText string
	Helper  string
	TaskID  string
}
