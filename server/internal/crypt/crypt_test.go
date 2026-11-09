package crypt

import (
	"encoding/base64"
	"strings"
	"testing"
)

func testKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

func TestEncryptDecrypt(t *testing.T) {
	key := testKey()
	ct, err := Encrypt(key, []byte("hello secret"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := Decrypt(key, ct)
	if err != nil {
		t.Fatal(err)
	}
	if string(pt) != "hello secret" {
		t.Fatalf("got %q", pt)
	}
}

func TestDecryptWrongKeyFails(t *testing.T) {
	ct, err := Encrypt(testKey(), []byte("hi"))
	if err != nil {
		t.Fatal(err)
	}
	other := testKey()
	other[0] ^= 1
	if _, err := Decrypt(other, ct); err == nil {
		t.Fatal("expected decryption to fail with wrong key")
	}
}

func TestParseKey(t *testing.T) {
	if k, err := ParseKey(""); err != nil || k != nil {
		t.Fatalf("empty key: %v %v", k, err)
	}
	good := base64.StdEncoding.EncodeToString(testKey())
	k, err := ParseKey(good)
	if err != nil || len(k) != 32 {
		t.Fatalf("got %v %v", k, err)
	}
	if _, err := ParseKey("not base64!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := ParseKey(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("expected error for wrong length")
	}
}

func TestEncryptNoKey(t *testing.T) {
	if _, err := Encrypt(nil, []byte("x")); err == nil {
		t.Fatal("expected error with no key")
	}
}

func TestDecryptGarbage(t *testing.T) {
	if _, err := Decrypt(testKey(), strings.Repeat("a", 4)); err == nil {
		t.Fatal("expected error on too-short ciphertext")
	}
}
