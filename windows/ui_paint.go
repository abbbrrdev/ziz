//go:build windows

package main

import (
	"time"
	"unsafe"
)

func paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	fill := func(r rect, color uintptr) {
		b, _, _ := pCreateSolidBrush.Call(color)
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), b)
		pDeleteObject.Call(b)
	}
	text := func(s string, font uintptr, r rect, color uintptr, flags uintptr) {
		pSelectObject.Call(hdc, font)
		pSetTextColor.Call(hdc, color)
		pSetBkMode.Call(hdc, 1)
		pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(wstr(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	}
	ui.mu.Lock()
	mode, status, hint, listening, lvl, button := ui.mode, ui.text, ui.hint, ui.listening, ui.level, ui.button
	ui.mu.Unlock()
	t := float64(time.Now().UnixMilli()) / 1000

	switch hwnd {
	case ui.bar:
		fill(rc, rgb(0, 0, 0))
		switch mode {
		case barInput:
			// five bars that move with the voice
			for i := range 5 {
				h := int32(6)
				if listening {
					w := 0.35 + 0.65*abs(sinApprox(t*7+float64(i)*0.9))
					h = int32(4 + 26*w*max(0.25, lvl*1.4))
				}
				x := int32(22 + i*8)
				fill(rect{x, 32 - h/2, x + 4, 32 + h/2}, rgb(255, 255, 255))
			}
			if hint != "" {
				text(hint, ui.smallFont, rect{70, 46, rc.Right - 20, rc.Bottom}, rgb(140, 140, 140), dtSingleLine)
			} else if listening {
				text("говорите… или напишите · Enter — отправить · Esc — закрыть", ui.smallFont, rect{70, 46, rc.Right - 20, rc.Bottom}, rgb(110, 110, 110), dtSingleLine)
			}
		case barWorking, barAnswer:
			prefix := "✦  "
			if mode == barWorking {
				prefix = []string{"◐  ", "◓  ", "◑  ", "◒  "}[int(t*4)%4]
			}
			text(prefix+status, ui.font, rect{22, 8, rc.Right - 22, 42}, rgb(255, 255, 255), dtSingleLine|dtVCenter)
			text(hint, ui.smallFont, rect{22, 42, rc.Right - 22, rc.Bottom}, rgb(140, 140, 140), dtSingleLine)
		}
	case ui.orb:
		fill(rc, rgb(255, 0, 255)) // colour key: transparent
		hollow, _, _ := pGetStockObject.Call(5)
		pSelectObject.Call(hdc, hollow)
		for i := range 3 {
			p := frac(t*0.8 + float64(i)/3)
			r := int32(14 + 30*p + 16*lvl)
			pen, _, _ := pCreatePen.Call(0, 2, rgb(byte(255*(1-p)), byte(255*(1-p)), byte(255*(1-p))))
			old, _, _ := pSelectObject.Call(hdc, pen)
			pEllipse.Call(hdc, uintptr(55-r), uintptr(55-r), uintptr(55+r), uintptr(55+r))
			pSelectObject.Call(hdc, old)
			pDeleteObject.Call(pen)
		}
		b, _, _ := pCreateSolidBrush.Call(rgb(15, 15, 15))
		old, _, _ := pSelectObject.Call(hdc, b)
		r := int32(15 + 6*lvl)
		pEllipse.Call(hdc, uintptr(55-r), uintptr(55-r), uintptr(55+r), uintptr(55+r))
		pSelectObject.Call(hdc, old)
		pDeleteObject.Call(b)
		text("🎤", ui.smallFont, rect{0, 0, 110, 110}, rgb(255, 255, 255), dtCenter|dtVCenter|dtSingleLine)
	case ui.mark:
		fill(rc, rgb(255, 0, 255))
		pen, _, _ := pCreatePen.Call(0, 6, rgb(255, 255, 255))
		old, _, _ := pSelectObject.Call(hdc, pen)
		hollow, _, _ := pGetStockObject.Call(5)
		pSelectObject.Call(hdc, hollow)
		pEllipse.Call(hdc, 4, 4, 52, 52)
		inner, _, _ := pCreatePen.Call(0, 2, rgb(20, 20, 20))
		pSelectObject.Call(hdc, inner)
		pEllipse.Call(hdc, 4, 4, 52, 52)
		pSelectObject.Call(hdc, old)
		pDeleteObject.Call(pen)
		pDeleteObject.Call(inner)
	case ui.help:
		switch button {
		case stateListening:
			fill(rc, rgb(150, 30, 30))
			text("●\nСлушаю\n(нажмите ещё)", ui.font, rc, rgb(255, 255, 255), dtCenter|dtWordBreak)
		case stateWorking:
			fill(rc, rgb(60, 60, 60))
			text("…\nДелаю\n(нажать — стоп)", ui.font, rc, rgb(255, 255, 255), dtCenter|dtWordBreak)
		default:
			fill(rc, rgb(20, 20, 20))
			r := rc
			r.Top += 18
			text("🎤\nПомоги\n(F9)", ui.bigFont, r, rgb(255, 255, 255), dtCenter|dtWordBreak)
		}
	}
}

func frac(x float64) float64 { return x - float64(int64(x)) }

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// sinApprox is a cheap sine (Bhaskara) — enough for an animation.
func sinApprox(x float64) float64 {
	const pi = 3.141592653589793
	x = x - 2*pi*float64(int64(x/(2*pi)))
	if x < 0 {
		x += 2 * pi
	}
	sign := 1.0
	if x > pi {
		x -= pi
		sign = -1
	}
	return sign * 16 * x * (pi - x) / (5*pi*pi - 4*x*(pi-x))
}
