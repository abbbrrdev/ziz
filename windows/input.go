//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

// The model sees a screenshot that may be scaled down (big monitors);
// scale maps its coordinates back to real screen pixels.
var scale = 1.0

func screenSize() (int, int) {
	w, _, _ := pGetSystemMetrics.Call(smCXScreen)
	h, _, _ := pGetSystemMetrics.Call(smCYScreen)
	return int(w), int(h)
}

// screenshotPNG captures the primary screen (our own windows are excluded
// from capture by SetWindowDisplayAffinity). Screens wider than 1920 px are
// scaled down so the model sees a readable image.
func screenshotPNG() ([]byte, error) {
	w, h := screenSize()
	if w == 0 || h == 0 {
		return nil, errors.New("не удалось узнать размер экрана")
	}
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("GetDC")
	}
	defer pReleaseDC.Call(0, screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	defer pDeleteDC.Call(mem)
	bmp, _, _ := pCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer pSelectObject.Call(mem, old)
	if r, _, _ := pBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, 0, 0, srccopy|captureblt); r == 0 {
		return nil, errors.New("BitBlt не сработал")
	}
	hdr := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	hdr.Size = uint32(unsafe.Sizeof(hdr))
	buf := make([]byte, w*h*4)
	if r, _, _ := pGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&hdr)), 0); r == 0 {
		return nil, errors.New("GetDIBits не сработал")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(buf); i += 4 { // BGRA → RGBA
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = buf[i+2], buf[i+1], buf[i], 255
	}
	var out image.Image = img
	scale = 1
	if w > 1920 {
		scale = float64(w) / 1920
		out = downscale(img, 1920, int(float64(h)/scale))
	}
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&b, out); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// downscale is a box filter, good enough for UI screenshots.
func downscale(src *image.RGBA, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for y := range h {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var r, g, b, n int
			for yy := y0; yy < y1; yy++ {
				o := yy*src.Stride + x0*4
				for xx := x0; xx < x1; xx++ {
					r += int(src.Pix[o])
					g += int(src.Pix[o+1])
					b += int(src.Pix[o+2])
					o += 4
					n++
				}
			}
			d := y*dst.Stride + x*4
			dst.Pix[d], dst.Pix[d+1], dst.Pix[d+2], dst.Pix[d+3] = byte(r/n), byte(g/n), byte(b/n), 255
		}
	}
	return dst
}

func toScreen(x, y int) (int32, int32) { return int32(float64(x) * scale), int32(float64(y) * scale) }

func moveTo(x, y int) {
	rx, ry := toScreen(x, y)
	pSetCursorPos.Call(uintptr(rx), uintptr(ry))
	showMark(int(rx), int(ry))
}

func mouse(flags uint32, data int32) {
	in := mInput{Type: inputMouse, Mi: mouseInput{Flags: flags, MouseData: uint32(data)}}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func key(vk uint16, up bool) {
	in := kInput{Type: inputKeyboard, Ki: kbdInput{Vk: vk}}
	if extendedKeys[vk] {
		in.Ki.Flags |= keyeventfExtended
	}
	if up {
		in.Ki.Flags |= keyeventfKeyUp
	}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func perform(a Action) error {
	switch a.Type {
	case "click", "double_click":
		down, up := uint32(mouseeventfLeftDown), uint32(mouseeventfLeftUp)
		switch strings.ToLower(a.Button) {
		case "right":
			down, up = mouseeventfRightDown, mouseeventfRightUp
		case "middle", "wheel":
			down, up = mouseeventfMiddleDown, mouseeventfMiddleUp
		}
		moveTo(a.X, a.Y)
		time.Sleep(60 * time.Millisecond)
		mods := modifierVKs(a.Keys)
		for _, m := range mods {
			key(m, false)
		}
		n := 1
		if a.Type == "double_click" {
			n = 2
		}
		for i := range n {
			mouse(down, 0)
			mouse(up, 0)
			if i < n-1 {
				time.Sleep(70 * time.Millisecond)
			}
		}
		for i := len(mods) - 1; i >= 0; i-- {
			key(mods[i], true)
		}
	case "move":
		moveTo(a.X, a.Y)
	case "drag":
		if len(a.Path) == 0 {
			return errors.New("drag без пути")
		}
		moveTo(a.Path[0].X, a.Path[0].Y)
		mouse(mouseeventfLeftDown, 0)
		for _, p := range a.Path[1:] {
			time.Sleep(30 * time.Millisecond)
			moveTo(p.X, p.Y)
		}
		mouse(mouseeventfLeftUp, 0)
	case "scroll":
		if a.X != 0 || a.Y != 0 {
			moveTo(a.X, a.Y)
		}
		// the model: scroll_y in pixels, positive = down; Windows: 120 per notch, positive = up
		if a.ScrollY != 0 {
			mouse(mouseeventfWheel, -int32(a.ScrollY)*120/100)
		}
		if a.ScrollX != 0 {
			mouse(mouseeventfHWheel, int32(a.ScrollX)*120/100)
		}
	case "keypress":
		return keypress(a.Keys)
	case "type":
		typeText(a.Text)
	case "wait":
		time.Sleep(time.Second)
	case "screenshot":
	default:
		return fmt.Errorf("неизвестное действие %s", a.Type)
	}
	return nil
}

func typeText(s string) {
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		if r == '\n' {
			key(0x0D, false)
			key(0x0D, true)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			for _, up := range []bool{false, true} {
				in := kInput{Type: inputKeyboard, Ki: kbdInput{Scan: u, Flags: keyeventfUnicode}}
				if up {
					in.Ki.Flags |= keyeventfKeyUp
				}
				pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
			}
		}
		time.Sleep(4 * time.Millisecond)
	}
}

func keypress(keys []string) error {
	mods := modifierVKs(keys)
	var main []uint16
	for _, k := range keys {
		if _, isMod := modifiers[strings.ToUpper(k)]; isMod {
			continue
		}
		vk, ok := vkCode(k)
		if !ok {
			return fmt.Errorf("неизвестная клавиша %s", k)
		}
		main = append(main, vk)
	}
	if len(main) == 0 && len(mods) > 0 { // e.g. just WIN: press and release it
		main, mods = mods[len(mods)-1:], mods[:len(mods)-1]
	}
	for _, m := range mods {
		key(m, false)
	}
	for _, k := range main {
		key(k, false)
		key(k, true)
	}
	for i := len(mods) - 1; i >= 0; i-- {
		key(mods[i], true)
	}
	return nil
}

var modifiers = map[string]uint16{
	"CTRL": 0x11, "CONTROL": 0x11, "SHIFT": 0x10, "ALT": 0x12, "OPTION": 0x12,
	"WIN": 0x5B, "CMD": 0x5B, "COMMAND": 0x5B, "META": 0x5B, "SUPER": 0x5B,
}

func modifierVKs(keys []string) []uint16 {
	var out []uint16
	for _, k := range keys {
		if vk, ok := modifiers[strings.ToUpper(k)]; ok {
			out = append(out, vk)
		}
	}
	return out
}

var named = map[string]uint16{
	"ENTER": 0x0D, "RETURN": 0x0D, "TAB": 0x09, "SPACE": 0x20, " ": 0x20, "BACKSPACE": 0x08,
	"ESC": 0x1B, "ESCAPE": 0x1B, "DELETE": 0x2E, "DEL": 0x2E, "INSERT": 0x2D,
	"LEFT": 0x25, "ARROWLEFT": 0x25, "UP": 0x26, "ARROWUP": 0x26, "RIGHT": 0x27, "ARROWRIGHT": 0x27,
	"DOWN": 0x28, "ARROWDOWN": 0x28, "HOME": 0x24, "END": 0x23, "PAGEUP": 0x21, "PAGEDOWN": 0x22,
	"F1": 0x70, "F2": 0x71, "F3": 0x72, "F4": 0x73, "F5": 0x74, "F6": 0x75,
	"F7": 0x76, "F8": 0x77, "F9": 0x78, "F10": 0x79, "F11": 0x7A, "F12": 0x7B,
	"-": 0xBD, "=": 0xBB, ",": 0xBC, ".": 0xBE, "/": 0xBF, ";": 0xBA, "'": 0xDE, "[": 0xDB, "]": 0xDD, "\\": 0xDC, "`": 0xC0,
}

var extendedKeys = map[uint16]bool{0x25: true, 0x26: true, 0x27: true, 0x28: true, 0x24: true, 0x23: true,
	0x21: true, 0x22: true, 0x2E: true, 0x2D: true, 0x5B: true}

func vkCode(k string) (uint16, bool) {
	if vk, ok := named[strings.ToUpper(k)]; ok {
		return vk, true
	}
	if len(k) == 1 {
		c := strings.ToUpper(k)[0]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return uint16(c), true
		}
	}
	return 0, false
}
