package imessage

import "bytes"

// decodeAttributedBody extracts the plain text from a message's attributedBody
// (an NSAttributedString archived with Apple's "typedstream" format).
// Since macOS Ventura, Messages often leaves message.text NULL and stores the
// text only here.
//
// Layout after the "NSString" class name: 5 bytes of header
// (01 94 84 01 2B), then a length prefix and UTF-8 bytes:
//
//	len < 0x81      → 1-byte length
//	0x81 + 2 bytes  → little-endian uint16 length
//	0x82 + 4 bytes  → little-endian uint32 length
func decodeAttributedBody(b []byte) string {
	_, rest, ok := bytes.Cut(b, []byte("NSString"))
	if !ok || len(rest) < 6 {
		return ""
	}
	rest = rest[5:]

	var n, hdr int
	switch rest[0] {
	case 0x81:
		if len(rest) < 3 {
			return ""
		}
		n, hdr = int(rest[1])|int(rest[2])<<8, 3
	case 0x82:
		if len(rest) < 5 {
			return ""
		}
		n, hdr = int(rest[1])|int(rest[2])<<8|int(rest[3])<<16|int(rest[4])<<24, 5
	default:
		n, hdr = int(rest[0]), 1
	}
	if hdr+n > len(rest) {
		return ""
	}
	return string(rest[hdr : hdr+n])
}
