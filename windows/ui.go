//go:build windows

package main

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// The windows Ziz shows, all always-on-top and hidden from screenshots:
//   - the bar at the top centre (like the island on a Mac): type a request,
//     see what Ziz is doing and its answer;
//   - the orb next to the cursor while listening;
//   - the ring where Ziz is about to click;
//   - optionally the big «🎤 Помоги» button in the corner (tray menu);
//   - the tray icon with the menu.

type barMode int

const (
	barHidden barMode = iota
	barInput
	barWorking
	barAnswer
)

type buttonState int

const (
	stateIdle buttonState = iota
	stateListening
	stateWorking
)

const (
	wmRefresh = wmApp + 1
	wmTray    = wmApp + 2

	menuState = 1 + iota
	menuAsk
	menuStop
	menuLink
	menuUnlink
	menuHelpButton
	menuAbout
	menuQuit
)

const barW, barH = 680, 64

// Callbacks into the app (called on their own goroutines).
type uiCallbacks struct {
	hotkey, helpPress, typing, cancel func()
	submit                            func(string)
	menu                              func(id int)
}

var ui struct {
	mu                         sync.Mutex
	cb                         uiCallbacks
	bar, edit, orb, mark, help uintptr
	mode                       barMode
	text, hint                 string
	listening                  bool
	level                      float64
	focusEdit                  bool
	markX, markY               int
	markOn, helpOn             bool
	button                     buttonState
	trayState                  string
	linked                     bool
	font, bigFont, smallFont   uintptr
	black                      uintptr
	hideAt                     time.Time
}

func refresh() {
	ui.mu.Lock()
	h := ui.bar
	ui.mu.Unlock()
	if h != 0 {
		pPostMessageW.Call(h, wmRefresh, 0, 0)
	}
}

// ---- called by the app ----

func showInput(listening bool) {
	ui.mu.Lock()
	ui.mode, ui.listening, ui.hint, ui.focusEdit, ui.level = barInput, listening, "", true, 0
	ui.hideAt = time.Time{}
	ui.mu.Unlock()
	refresh()
}

func setHint(h string) {
	ui.mu.Lock()
	ui.hint = h
	ui.mu.Unlock()
	refresh()
}

func setLevel(l float64) {
	ui.mu.Lock()
	ui.level = l
	ui.mu.Unlock()
}

func stopListeningUI() {
	ui.mu.Lock()
	ui.listening, ui.level = false, 0
	ui.mu.Unlock()
	refresh()
}

func showWorking(text string) {
	ui.mu.Lock()
	ui.mode, ui.text, ui.hint, ui.listening = barWorking, text, "Ctrl+Alt+Space — остановить", false
	ui.button, ui.hideAt = stateWorking, time.Time{}
	ui.mu.Unlock()
	refresh()
}

func showAnswer(text, hint string, d time.Duration) {
	ui.mu.Lock()
	ui.mode, ui.text, ui.hint, ui.listening = barAnswer, text, hint, false
	ui.button, ui.hideAt = stateIdle, time.Now().Add(d)
	ui.mu.Unlock()
	refresh()
}

func hideBar() {
	ui.mu.Lock()
	ui.mode, ui.listening = barHidden, false
	if ui.button != stateWorking {
		ui.button = stateIdle
	}
	ui.mu.Unlock()
	refresh()
}

func barOpen() barMode {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	return ui.mode
}

func setButton(s buttonState) {
	ui.mu.Lock()
	ui.button = s
	ui.mu.Unlock()
	refresh()
}

func showMark(x, y int) {
	ui.mu.Lock()
	ui.markX, ui.markY, ui.markOn = x, y, true
	ui.mu.Unlock()
	refresh()
}

func hideMark() {
	ui.mu.Lock()
	ui.markOn = false
	ui.mu.Unlock()
	refresh()
}

func setTray(state string, linked bool) {
	ui.mu.Lock()
	ui.trayState, ui.linked = state, linked
	ui.mu.Unlock()
}

func setHelpButton(on bool) {
	ui.mu.Lock()
	ui.helpOn = on
	ui.mu.Unlock()
	refresh()
}

// ---- the UI thread ----

func runUI(cb uiCallbacks) {
	runtime.LockOSThread()
	ui.cb = cb
	inst, _, _ := pGetModuleHandleW.Call(0)
	arrow, _, _ := pLoadCursorW.Call(0, 32512) // IDC_ARROW
	cls := wndClassEx{WndProc: syscall.NewCallback(wndProc), Instance: inst, Cursor: arrow, ClassName: wstr("Ziz")}
	cls.Size = uint32(unsafe.Sizeof(cls))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&cls)))

	ui.font, _, _ = pCreateFontW.Call(negPx(20), 0, 0, 0, 500, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wstr("Segoe UI"))))
	ui.bigFont, _, _ = pCreateFontW.Call(negPx(22), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wstr("Segoe UI"))))
	ui.smallFont, _, _ = pCreateFontW.Call(negPx(14), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wstr("Segoe UI"))))
	ui.black, _, _ = pCreateSolidBrush.Call(rgb(0, 0, 0))

	w, _ := screenSize()
	create := func(ex uint32, style uint32, x, y, cw, ch int32) uintptr {
		hwnd, _, _ := pCreateWindowExW.Call(uintptr(ex), uintptr(unsafe.Pointer(cls.ClassName)), uintptr(unsafe.Pointer(wstr("Ziz"))),
			uintptr(style), uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), 0, 0, inst, 0)
		pSetWindowDisplayAffinity.Call(hwnd, wdaExcludeFromCapture)
		return hwnd
	}
	bar := create(wsExTopmost|wsExToolWindow, wsPopup, int32((w-barW)/2), 0, barW, barH)
	edit, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(wstr("EDIT"))), 0, wsChild|esAutoHScroll,
		70, 18, barW-140, 30, bar, 100, inst, 0)
	pSendMessageW.Call(edit, 0x0030, ui.font, 1) // WM_SETFONT
	orb := create(wsExTopmost|wsExToolWindow|wsExNoActivate|wsExLayered|wsExTransparent, wsPopup, 0, 0, 110, 110)
	pSetLayeredWindowAttributes.Call(orb, rgb(255, 0, 255), 0, lwaColorkey)
	mark := create(wsExTopmost|wsExToolWindow|wsExNoActivate|wsExLayered|wsExTransparent, wsPopup, 0, 0, 56, 56)
	pSetLayeredWindowAttributes.Call(mark, rgb(255, 0, 255), 0, lwaColorkey)
	var work rect
	pGetWorkArea.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0)
	help := create(wsExTopmost|wsExToolWindow|wsExNoActivate, wsPopup, work.Right-144, work.Bottom-144, 120, 120)

	ui.mu.Lock()
	ui.bar, ui.edit, ui.orb, ui.mark, ui.help = bar, edit, orb, mark, help
	ui.mu.Unlock()

	pRegisterHotKey.Call(bar, 1, modControl|modAlt|modNoRepeat, 0x20) // Ctrl+Alt+Space
	pRegisterHotKey.Call(bar, 2, modNoRepeat, 0x78)                   // F9 — for the big button users
	pSetTimer.Call(bar, 1, 50, 0)                                     // animation + auto-hide

	icon, _, _ := pLoadIconW.Call(0, 32512) // IDI_APPLICATION
	nid := notifyIconData{Wnd: bar, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray, Icon: icon}
	nid.Size = uint32(unsafe.Sizeof(nid))
	copy(nid.Tip[:], syscall.StringToUTF16("Ziz — Ctrl+Alt+Space"))
	pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	refresh()

	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if m.Message == wmKeyDown && m.Hwnd == edit {
			switch m.WParam {
			case vkReturn:
				text := getText(edit)
				if ui.cb.submit != nil {
					go ui.cb.submit(text)
				}
				continue
			case vkEscape:
				if ui.cb.cancel != nil {
					go ui.cb.cancel()
				}
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func getText(hwnd uintptr) string {
	buf := make([]uint16, 1024)
	n, _, _ := pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmHotkey:
		if wParam == 2 && !ui.helpOn {
			break
		}
		if ui.cb.hotkey != nil {
			go ui.cb.hotkey()
		}
		return 0
	case wmLButtonUp:
		if hwnd == ui.help && ui.cb.helpPress != nil {
			go ui.cb.helpPress()
		}
		return 0
	case wmCommand:
		if lParam == ui.edit && wParam>>16 == enChange && getText(ui.edit) != "" && ui.cb.typing != nil {
			go ui.cb.typing()
		}
		return 0
	case wmCtlColorEdit:
		pSetTextColor.Call(wParam, rgb(255, 255, 255))
		pSetBkColor.Call(wParam, rgb(0, 0, 0))
		return ui.black
	case wmTray:
		if lParam == wmLButtonUp || lParam == wmRButtonUp {
			trayMenu(hwnd)
		}
		return 0
	case wmTimer:
		ui.mu.Lock()
		listening, mode, hideAt := ui.listening, ui.mode, ui.hideAt
		ui.mu.Unlock()
		if listening {
			pInvalidateRect.Call(ui.bar, 0, 1)
			pInvalidateRect.Call(ui.orb, 0, 1)
		}
		if mode == barAnswer && !hideAt.IsZero() && time.Now().After(hideAt) {
			hideBar()
		}
		return 0
	case wmRefresh:
		apply()
		return 0
	case wmPaint:
		paint(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return r
}

// apply shows/hides/moves windows to match the state.
func apply() {
	ui.mu.Lock()
	mode, listening, focus, markOn, mx, my, helpOn := ui.mode, ui.listening, ui.focusEdit, ui.markOn, ui.markX, ui.markY, ui.helpOn
	ui.focusEdit = false
	ui.mu.Unlock()

	switch mode {
	case barHidden:
		pShowWindow.Call(ui.bar, swHide)
	case barInput:
		pShowWindow.Call(ui.edit, swShow)
		pShowWindow.Call(ui.bar, swShow)
		if focus {
			pSetWindowTextW.Call(ui.edit, uintptr(unsafe.Pointer(wstr(""))))
			pSetForegroundWindow.Call(ui.bar)
			pSetFocus.Call(ui.edit)
		}
	default:
		pShowWindow.Call(ui.edit, swHide)
		pShowWindow.Call(ui.bar, swShowNA)
	}
	pInvalidateRect.Call(ui.bar, 0, 1)

	if listening {
		var p point
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		pSetWindowPos.Call(ui.orb, hwndTopmost, uintptr(p.X+16), uintptr(p.Y+16), 0, 0, swpNoActivate|swpNoSize|swpShowWindow)
	} else {
		pShowWindow.Call(ui.orb, swHide)
	}
	if markOn {
		pSetWindowPos.Call(ui.mark, hwndTopmost, uintptr(mx-28), uintptr(my-28), 0, 0, swpNoActivate|swpNoSize|swpShowWindow)
	} else {
		pShowWindow.Call(ui.mark, swHide)
	}
	if helpOn {
		pShowWindow.Call(ui.help, swShowNA)
		pInvalidateRect.Call(ui.help, 0, 1)
	} else {
		pShowWindow.Call(ui.help, swHide)
	}
}

func trayMenu(hwnd uintptr) {
	ui.mu.Lock()
	state, linked, helpOn := ui.trayState, ui.linked, ui.helpOn
	ui.mu.Unlock()
	m, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(m)
	item := func(id int, flags uint32, text string) {
		pAppendMenuW.Call(m, uintptr(flags), uintptr(id), uintptr(unsafe.Pointer(wstr(text))))
	}
	check := func(on bool) uint32 {
		if on {
			return mfChecked
		}
		return 0
	}
	item(menuState, mfGrayed, state)
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	item(menuAsk, mfString, "Спросить Ziz\tCtrl+Alt+Space")
	item(menuStop, mfString, "Стоп")
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	if linked {
		item(menuLink, mfGrayed, "Связан с Telegram/WhatsApp ✓")
		item(menuUnlink, mfString, "Отвязать")
	} else {
		item(menuLink, mfString, "Связать с Telegram/WhatsApp…")
	}
	item(menuHelpButton, mfString|check(helpOn), "Кнопка «Помоги» на экране (F9)")
	item(menuAbout, mfString, "О программе…")
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	item(menuQuit, mfString, "Выйти из Ziz")
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pSetForegroundWindow.Call(hwnd)
	id, _, _ := pTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightAlign|tpmBottomAlign, uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
	if id == menuQuit {
		pPostQuitMessage.Call(0)
		return
	}
	if id != 0 && ui.cb.menu != nil {
		go ui.cb.menu(int(id))
	}
}

// negPx is a negative font height (character height in pixels) as a uintptr argument.
func negPx(px int32) uintptr { v := -px; return uintptr(uint32(v)) }
