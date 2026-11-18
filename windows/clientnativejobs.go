//go:build windows

package main

import (
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

// paste / open_url (задача "desktop ux round 2" п.4/7): two Job kinds the
// server's AgentDesktopRunner sends for things agent-desktop itself can't
// do reliably — pasting a long ready text instead of typing it character
// by character (unreliable for long paragraphs, and some editors draw the
// document on a canvas with no normal text field — e.g. Google Docs), and
// opening a web address with the system's default browser instead of
// typing into an address bar. Neither goes through the agent-desktop
// subprocess — runAgentDesktop only runs Job.Kind == "desk".

// keybdInput mirrors the Win32 KEYBDINPUT struct exactly (field order and
// size matter — SendInput reads this as raw memory).
type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// inputEvent mirrors one INPUT element for the keyboard-only case: Go
// naturally pads Ki to an 8-byte boundary (it contains a uintptr) exactly
// like the C union does, so this has the same layout SendInput expects as
// long as cbSize below matches unsafe.Sizeof(inputEvent{}).
type inputEvent struct {
	typ uint32
	ki  keybdInput
}

func sendKey(vk uint16, up bool) inputEvent {
	e := inputEvent{typ: inputKeyboard, ki: keybdInput{wVk: vk}}
	if up {
		e.ki.dwFlags = keyeventfKeyUp
	}
	return e
}

// sendCtrlV posts a synthetic Ctrl+V to whatever currently has keyboard
// focus — unlike the quick-ask write_text path, a desk task has already
// brought the right app/field forward itself (launch, click), so there's
// no separate "app to activate" here.
func sendCtrlV() error {
	events := []inputEvent{
		sendKey(vkControl, false),
		sendKey(vkV, false),
		sendKey(vkV, true),
		sendKey(vkControl, true),
	}
	r, _, err := pSendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(inputEvent{}))
	if r != uintptr(len(events)) {
		return fmt.Errorf("SendInput: %v", err)
	}
	return nil
}

// setClipboardText replaces the clipboard with text (CF_UNICODETEXT).
// Ownership of the allocated memory passes to the system on success — it
// must not be freed by the caller then.
func setClipboardText(text string) error {
	u16, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		return errors.New("OpenClipboard не удался")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	size := uintptr(len(u16)) * 2
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return errors.New("GlobalAlloc не удался")
	}
	dst, _, _ := pGlobalLock.Call(h)
	if dst == 0 {
		pGlobalFree.Call(h)
		return errors.New("GlobalLock не удался")
	}
	pRtlMoveMemory.Call(dst, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16))*2)
	pGlobalUnlock.Call(h)
	if r, _, _ := pSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		pGlobalFree.Call(h)
		return errors.New("SetClipboardData не удался")
	}
	return nil
}

// getClipboardText reads the current clipboard text, if any — used to
// restore it after a paste.
func getClipboardText() (string, bool) {
	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		return "", false
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", false
	}
	src, _, _ := pGlobalLock.Call(h)
	if src == 0 {
		return "", false
	}
	defer pGlobalUnlock.Call(h)
	size, _, _ := pGlobalSize.Call(h)
	count := int(size) / 2
	if count <= 0 {
		return "", false
	}
	buf := make([]uint16, count)
	pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), src, uintptr(count)*2)
	return syscall.UTF16ToString(buf), true
}

// runPaste inserts text via the clipboard — Ctrl+V — then restores
// whatever was on the clipboard before.
func runPaste(text string) error {
	if text == "" {
		return errors.New("сервер не передал текст для вставки")
	}
	previous, hadPrevious := getClipboardText()
	if err := setClipboardText(text); err != nil {
		return err
	}
	time.Sleep(150 * time.Millisecond)
	err := sendCtrlV()
	time.Sleep(400 * time.Millisecond)
	if hadPrevious {
		_ = setClipboardText(previous)
	}
	return err
}

// openURL opens a web address with the system's default browser (whatever
// that is, with the person's own logins) instead of typing it into some
// browser's address bar.
func openURL(u string) error {
	r, _, _ := pShellExecuteW.Call(0, ptr("open"), ptr(u), 0, 0, swShowNormalIcon)
	if r <= 32 { // HINSTANCE error codes are <=32; success is any larger value
		return fmt.Errorf("не удалось открыть адрес (код %d)", r)
	}
	return nil
}
