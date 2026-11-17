//go:build windows

// Задача 44: runs agent-desktop (https://github.com/vercel-labs/agent-desktop,
// Apache-2.0) as a subprocess for every "desk" job. The server decides the
// full command and argument list; this file only executes it and returns
// the raw JSON envelope — never parsed, never edited.
//
// Packaging note (not done here — needs the actual binary + build.bat/Makefile
// changes, which this environment can't run): ship agent-desktop.exe next
// to Ziz.exe (preferred over relying on a PATH install, which may be
// missing or a different version on a fresh Windows machine) plus its
// LICENSE/NOTICE per Apache-2.0. agentDesktopPath below falls back to PATH
// so the app still works before that packaging step lands.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var errAgentDesktopNotFound = errors.New("agent-desktop не найден на этом компьютере")

// agentDesktopPath returns the exe next to Ziz.exe if present, else
// whatever "agent-desktop.exe" resolves to on PATH, else "".
func agentDesktopPath() string {
	if exe, err := os.Executable(); err == nil {
		bundled := filepath.Join(filepath.Dir(exe), "agent-desktop.exe")
		if st, err := os.Stat(bundled); err == nil && !st.IsDir() {
			return bundled
		}
	}
	if p, err := exec.LookPath("agent-desktop.exe"); err == nil {
		return p
	}
	return ""
}

// agentDesktopVersion is checked once at startup; agent-desktop only
// changes with an app update, which restarts this process anyway.
func agentDesktopVersion() string {
	path := agentDesktopPath()
	if path == "" {
		return ""
	}
	cmd := exec.Command(path, "--version")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// runAgentDesktop runs `agent-desktop.exe <command> <args...>`, piping
// stdin when the server sent sensitive text (type/set-value) — never
// passed as a process argument, where any local process could read it.
// Unlike the step/screenshot path above, a non-zero exit code is not
// treated as failure on its own: agent-desktop's own JSON envelope
// (ok:false, error.code) is the result the server's runner parses, printed
// to stdout regardless of exit status.
func runAgentDesktop(command string, args []string, stdin string) (json.RawMessage, error) {
	if command == "" {
		return nil, errors.New("сервер не передал команду agent-desktop")
	}
	path := agentDesktopPath()
	if path == "" {
		return nil, errAgentDesktopNotFound
	}
	cmd := exec.Command(path, append([]string{command}, args...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 30 * time.Second
	_ = cmd.Run() // exit status alone is not an error — see doc comment above
	out := bytes.TrimSpace(stdout.Bytes())
	if len(out) == 0 {
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = "agent-desktop не вернул ответ"
		}
		return nil, errors.New(errText)
	}
	return json.RawMessage(out), nil
}
