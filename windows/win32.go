//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// Thin bindings to the Windows API (stdlib syscall only).

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")

	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	pGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	pMessageBoxW                   = user32.NewProc("MessageBoxW")
	pRegisterClassExW              = user32.NewProc("RegisterClassExW")
	pCreateWindowExW               = user32.NewProc("CreateWindowExW")
	pDefWindowProcW                = user32.NewProc("DefWindowProcW")
	pGetMessageW                   = user32.NewProc("GetMessageW")
	pTranslateMessage              = user32.NewProc("TranslateMessage")
	pDispatchMessageW              = user32.NewProc("DispatchMessageW")
	pPostMessageW                  = user32.NewProc("PostMessageW")
	pPostQuitMessage               = user32.NewProc("PostQuitMessage")
	pShowWindow                    = user32.NewProc("ShowWindow")
	pSetWindowPos                  = user32.NewProc("SetWindowPos")
	pInvalidateRect                = user32.NewProc("InvalidateRect")
	pBeginPaint                    = user32.NewProc("BeginPaint")
	pEndPaint                      = user32.NewProc("EndPaint")
	pFillRect                      = user32.NewProc("FillRect")
	pDrawTextW                     = user32.NewProc("DrawTextW")
	pGetClientRect                 = user32.NewProc("GetClientRect")
	pSetLayeredWindowAttributes    = user32.NewProc("SetLayeredWindowAttributes")
	pSetWindowDisplayAffinity      = user32.NewProc("SetWindowDisplayAffinity")
	pRegisterHotKey                = user32.NewProc("RegisterHotKey")
	pLoadCursorW                   = user32.NewProc("LoadCursorW")
	pGetWorkArea                   = user32.NewProc("SystemParametersInfoW")
	pSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	pSetFocus                      = user32.NewProc("SetFocus")
	pGetWindowTextW                = user32.NewProc("GetWindowTextW")
	pSetWindowTextW                = user32.NewProc("SetWindowTextW")
	pGetCursorPos                  = user32.NewProc("GetCursorPos")
	pSetTimer                      = user32.NewProc("SetTimer")
	pKillTimer                     = user32.NewProc("KillTimer")
	pCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	pAppendMenuW                   = user32.NewProc("AppendMenuW")
	pTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	pDestroyMenu                   = user32.NewProc("DestroyMenu")
	pLoadIconW                     = user32.NewProc("LoadIconW")
	pMoveWindow                    = user32.NewProc("MoveWindow")
	pIsWindowVisible               = user32.NewProc("IsWindowVisible")
	pSendMessageW                  = user32.NewProc("SendMessageW")
	// paste (задача "desktop ux round 2" п.4): clipboard + SendInput Ctrl+V,
	// instead of typing a long ready text character by character.
	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pEmptyClipboard   = user32.NewProc("EmptyClipboard")
	pSetClipboardData = user32.NewProc("SetClipboardData")
	pGetClipboardData = user32.NewProc("GetClipboardData")
	pSendInput        = user32.NewProc("SendInput")

	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pGlobalFree   = kernel32.NewProc("GlobalFree")
	pGlobalSize   = kernel32.NewProc("GlobalSize")
	// RtlMoveMemory (exported by kernel32.dll) copies into/out of the raw
	// OS-owned memory GlobalLock returns by address (a plain uintptr
	// argument) instead of reinterpreting that address as a Go
	// unsafe.Pointer ourselves — the address is memory the Windows memory
	// manager owns, not Go's GC heap, so there's nothing for Go's own
	// pointer safety rules to track anyway; this just keeps `go vet` from
	// flagging a legitimate syscall pattern as a suspicious uintptr→Pointer
	// conversion.
	pRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")

	// open_url (задача "desktop ux round 2" п.7): open an address with the
	// system's default browser instead of typing into an address bar.
	pShellExecuteW = shell32.NewProc("ShellExecuteW")

	pSelectObject     = gdi32.NewProc("SelectObject")
	pDeleteObject     = gdi32.NewProc("DeleteObject")
	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pSetTextColor     = gdi32.NewProc("SetTextColor")
	pSetBkMode        = gdi32.NewProc("SetBkMode")
	pCreateFontW      = gdi32.NewProc("CreateFontW")
	pEllipse          = gdi32.NewProc("Ellipse")
	pCreatePen        = gdi32.NewProc("CreatePen")
	pGetStockObject   = gdi32.NewProc("GetStockObject")
	pSetBkColor       = gdi32.NewProc("SetBkColor")
	pRoundRect        = gdi32.NewProc("RoundRect")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")

	shell32           = syscall.NewLazyDLL("shell32.dll")
	pShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	pWaveInOpen            = winmm.NewProc("waveInOpen")
	pWaveInPrepareHeader   = winmm.NewProc("waveInPrepareHeader")
	pWaveInUnprepareHeader = winmm.NewProc("waveInUnprepareHeader")
	pWaveInAddBuffer       = winmm.NewProc("waveInAddBuffer")
	pWaveInStart           = winmm.NewProc("waveInStart")
	pWaveInStop            = winmm.NewProc("waveInStop")
	pWaveInReset           = winmm.NewProc("waveInReset")
	pWaveInClose           = winmm.NewProc("waveInClose")
)

const (
	smCXScreen = 0
	smCYScreen = 1

	wsPopup         = 0x80000000
	wsVisible       = 0x10000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExTransparent = 0x00000020
	wsExNoActivate  = 0x08000000

	wmDestroy     = 0x0002
	wmPaint       = 0x000F
	wmLButtonUp   = 0x0202
	wmHotkey      = 0x0312
	wmNCHitTest   = 0x0084
	wmApp         = 0x8000
	htCaption     = 2
	htClient      = 1
	swShow        = 5
	swHide        = 0
	swShowNA      = 8
	hwndTopmost   = ^uintptr(0) // (HWND)-1
	swpNoActivate = 0x0010
	swpNoSize     = 0x0001
	swpShowWindow = 0x0040

	lwaAlpha    = 0x2
	lwaColorkey = 0x1

	wdaExcludeFromCapture = 0x11

	dtCenter     = 0x1
	dtVCenter    = 0x4
	dtWordBreak  = 0x10
	dtSingleLine = 0x20

	modNoRepeat = 0x4000

	whdrDone = 0x1

	wsChild        = 0x40000000
	esAutoHScroll  = 0x0080
	wmCommand      = 0x0111
	wmKeyDown      = 0x0100
	wmTimer        = 0x0113
	wmCtlColorEdit = 0x0133
	wmRButtonUp    = 0x0205
	enChange       = 0x0300
	vkReturn       = 0x0D
	vkEscape       = 0x1B
	modAlt         = 0x1
	modControl     = 0x2
	mfString       = 0x0
	mfGrayed       = 0x1
	mfChecked      = 0x8
	mfSeparator    = 0x800
	tpmReturnCmd   = 0x100
	tpmRightAlign  = 0x8
	tpmBottomAlign = 0x20
	nimAdd         = 0
	nimModify      = 1
	nimDelete      = 2
	nifMessage     = 0x1
	nifIcon        = 0x2
	nifTip         = 0x4
	emSetSel       = 0x00B1

	// paste/open_url (задача "desktop ux round 2" п.4/7).
	cfUnicodeText    = 13
	gmemMoveable     = 0x0002
	inputKeyboard    = 1
	keyeventfKeyUp   = 0x0002
	vkControl        = 0x11
	vkV              = 0x56
	swShowNormalIcon = 1
)

// NOTIFYICONDATAW (Windows Vista+ layout).
type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        [16]byte
	BalloonIcon     uintptr
}

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	_       uint32
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type paintStruct struct {
	Hdc        uintptr
	Erase      int32
	RcPaint    rect
	Restore    int32
	IncUpdate  int32
	RgbReserve [32]byte
}

func wstr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func messageBox(title, text string) {
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(wstr(text))), uintptr(unsafe.Pointer(wstr(title))), 0x40)
}

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

func ptr(s string) uintptr { return uintptr(unsafe.Pointer(wstr(s))) }

// screenSize is the primary display, in pixels — used to centre the bar and
// (formerly) to scale the legacy screenshot-based engine's coordinates;
// задача 45 removed that engine, this is now just window placement.
func screenSize() (int, int) {
	w, _, _ := pGetSystemMetrics.Call(smCXScreen)
	h, _, _ := pGetSystemMetrics.Call(smCYScreen)
	return int(w), int(h)
}
