package browser

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/ws"
)

func TestCDPCallOverFakeWebSocket(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Sec-WebSocket-Key")
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
		if err = rw.Flush(); err != nil {
			t.Error(err)
			return
		}
		var h [2]byte
		if _, err = io.ReadFull(rw.Reader, h[:]); err != nil {
			t.Error(err)
			return
		}
		n := int(h[1] & 0x7f)
		if n == 126 {
			var b [2]byte
			if _, err = io.ReadFull(rw.Reader, b[:]); err != nil {
				t.Error(err)
				return
			}
			n = int(binary.BigEndian.Uint16(b[:]))
		}
		mask := make([]byte, 4)
		if _, err = io.ReadFull(rw.Reader, mask); err != nil {
			t.Error(err)
			return
		}
		payload := make([]byte, n)
		if _, err = io.ReadFull(rw.Reader, payload); err != nil {
			t.Error(err)
			return
		}
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		var req struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
		}
		if err = json.Unmarshal(payload, &req); err != nil {
			t.Error(err)
			return
		}
		if req.Method != "Page.enable" {
			t.Errorf("method=%q", req.Method)
		}
		body, _ := json.Marshal(map[string]any{"id": req.ID, "result": map[string]any{"enabled": true}})
		frame := append([]byte{0x81, byte(len(body))}, body...)
		_, err = rw.Write(frame)
		if err != nil {
			t.Error(err)
			return
		}
		_ = rw.Flush()
		time.Sleep(20 * time.Millisecond)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := ws.Dial(ctx, "ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	s := &Session{ws: conn, pending: map[int64]chan cdpResponse{}}
	go s.readLoop()
	if _, err = s.call(ctx, "Page.enable", map[string]any{}); err != nil {
		t.Fatal(err)
	}
}
