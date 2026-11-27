package crypt

import (
	"bytes"
	"strings"
	"testing"
)

func TestContextFormatAndLegacy(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	plain := []byte("known private text")
	legacy, err := Encrypt(key, plain)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{legacy, mustEncryptContext(t, key, "memory", plain)} {
		got, err := DecryptContext(key, "memory", text)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("read: %v", err)
		}
	}
	v2 := mustEncryptContext(t, key, "memory", plain)
	if !strings.HasPrefix(v2, "ziz2:") {
		t.Fatal("missing version header")
	}
	if _, err := DecryptContext(key, "other", v2); err == nil {
		t.Fatal("wrong context accepted")
	}
	if _, err := DecryptContext(bytes.Repeat([]byte{8}, 32), "memory", v2); err == nil {
		t.Fatal("wrong key accepted")
	}
	if _, err := DecryptContext(key, "memory", "ziz3:"+legacy); err == nil {
		t.Fatal("unknown version accepted")
	}
}

func mustEncryptContext(t *testing.T, key []byte, context string, plain []byte) string {
	t.Helper()
	v, err := EncryptContext(key, context, plain)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
