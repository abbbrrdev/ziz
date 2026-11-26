//go:build windows

package main

import (
	"fmt"
	"os"
	"time"
)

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
