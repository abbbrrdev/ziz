package sites

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// qrModules is the one shared encoder behind both renderings below: a
// standards-compliant QR Code version 5, level L (up to 106 UTF-8 bytes). A
// site URL is intentionally short enough for this fixed, easily auditable
// stdlib-only encoder.
func qrModules(text string) ([][]bool, error) {
	if len(text) == 0 || len(text) > 106 {
		return nil, errors.New("site URL is too long for QR")
	}
	data := qrData([]byte(text))
	code := append(data, qrRemainder(data, 26)...)
	const size = 37 // QR version 5
	modules, function := newQRGrid(size), newQRGrid(size)
	drawQRFunctionPatterns(modules, function)
	drawQRCodewords(modules, function, code)
	applyQRMask0(modules, function)
	drawQRFormat(modules, function)
	return modules, nil
}

func qrSVG(text string) (string, error) {
	modules, err := qrModules(text)
	if err != nil {
		return "", err
	}
	return qrToSVG(modules), nil
}

// QRPNG renders the same QR code as a raster PNG, for messengers that only
// deliver photos, not inline SVG (задача 23 review item 11 — the QR must
// reach the person as a picture, never as a pasted link).
func QRPNG(text string) ([]byte, error) {
	modules, err := qrModules(text)
	if err != nil {
		return nil, err
	}
	return qrToPNG(modules), nil
}

func qrToPNG(m [][]bool) []byte {
	const (
		border = 4 // matches the SVG viewBox's quiet zone
		scale  = 8 // px per module; a 37-module code prints at 360px wide
	)
	side := (len(m) + border*2) * scale
	img := image.NewGray(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := range m {
		for x, dark := range m[y] {
			if !dark {
				continue
			}
			px, py := (x+border)*scale, (y+border)*scale
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetGray(px+dx, py+dy, color.Gray{Y: 0})
				}
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img) // image.Gray is always encodable; error is unreachable.
	return buf.Bytes()
}

func qrData(text []byte) []byte {
	// Version 5 byte mode: 4 mode bits + 8 count bits + content + terminator.
	bits := make([]bool, 0, 4+8+len(text)*8+4)
	appendBits := func(value, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, value>>i&1 != 0)
		}
	}
	appendBits(0x4, 4)
	appendBits(len(text), 8)
	for _, b := range text {
		appendBits(int(b), 8)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	out := make([]byte, 0, 108)
	for i := 0; i < len(bits); i += 8 {
		var b byte
		for j := 0; j < 8; j++ {
			if bits[i+j] {
				b |= 1 << (7 - j)
			}
		}
		out = append(out, b)
	}
	for toggle := false; len(out) < 108; toggle = !toggle {
		if toggle {
			out = append(out, 0x11)
		} else {
			out = append(out, 0xec)
		}
	}
	return out
}

// qrRemainder generates the 26 Reed-Solomon error-correction codewords for
// QR version 5 level L (one 108-byte data block). GF(256) uses x^8+x^4+x^3+x^2+1.
func qrRemainder(data []byte, degree int) []byte {
	divisor := make([]byte, degree)
	divisor[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := range divisor {
			divisor[j] = qrMultiply(divisor[j], root)
			if j+1 < degree {
				divisor[j] ^= divisor[j+1]
			}
		}
		root = qrMultiply(root, 2)
	}
	rem := make([]byte, degree)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i := range rem {
			rem[i] ^= qrMultiply(divisor[i], factor)
		}
	}
	return rem
}

func qrMultiply(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ byte((z>>7)*0x1d)
		if y>>uint(i)&1 != 0 {
			z ^= x
		}
	}
	return z
}

func newQRGrid(size int) [][]bool {
	g := make([][]bool, size)
	for i := range g {
		g[i] = make([]bool, size)
	}
	return g
}

func setQR(m, function [][]bool, x, y int, dark bool) {
	if y >= 0 && y < len(m) && x >= 0 && x < len(m) {
		m[y][x], function[y][x] = dark, true
	}
}

func drawQRFunctionPatterns(m, function [][]bool) {
	size := len(m)
	drawFinder := func(cx, cy int) {
		for y := -4; y <= 4; y++ {
			for x := -4; x <= 4; x++ {
				d := max(abs(x), abs(y))
				setQR(m, function, cx+x, cy+y, d != 2 && d != 4)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(size-4, 3)
	drawFinder(3, size-4)
	// Version 5 has one non-corner alignment pattern at (30,30).
	for y := -2; y <= 2; y++ {
		for x := -2; x <= 2; x++ {
			setQR(m, function, 30+x, 30+y, max(abs(x), abs(y)) != 1)
		}
	}
	for i := 0; i < size; i++ {
		if !function[i][6] {
			setQR(m, function, 6, i, i%2 == 0)
		}
		if !function[6][i] {
			setQR(m, function, i, 6, i%2 == 0)
		}
	}
	// Mark the exact format-information cells as function modules before
	// placing codewords. It is written again after masking below.
	drawQRFormat(m, function)
}

func drawQRCodewords(m, function [][]bool, data []byte) {
	size, bit := len(m), 0
	for right := size - 1; right > 0; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < size; vert++ {
			upward := (right+1)&2 == 0
			y := vert
			if upward {
				y = size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				x := right - j
				if function[y][x] {
					continue
				}
				if bit < len(data)*8 {
					m[y][x] = data[bit>>3]>>uint(7-bit&7)&1 != 0
				}
				bit++
			}
		}
	}
}

func applyQRMask0(m, function [][]bool) {
	for y := range m {
		for x := range m[y] {
			if !function[y][x] && (x+y)%2 == 0 {
				m[y][x] = !m[y][x]
			}
		}
	}
}

func drawQRFormat(m, function [][]bool) {
	// Error-correction level L + mask 0, BCH-protected and XOR-masked.
	const bits = 0x77c4
	size := len(m)
	bit := func(i int) bool { return bits>>uint(i)&1 != 0 }
	for i := 0; i <= 5; i++ {
		setQR(m, function, 8, i, bit(i))
	}
	setQR(m, function, 8, 7, bit(6))
	setQR(m, function, 8, 8, bit(7))
	setQR(m, function, 7, 8, bit(8))
	for i := 9; i < 15; i++ {
		setQR(m, function, 14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		setQR(m, function, size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		setQR(m, function, 8, size-15+i, bit(i))
	}
	setQR(m, function, 8, size-8, true)
}

func qrToSVG(m [][]bool) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 45 45" role="img" aria-label="QR-код"><rect width="45" height="45" fill="#fff"/><path fill="#000" d="`)
	for y := range m {
		for x, dark := range m[y] {
			if dark {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
