// Package crypt encrypts secrets Ziz must keep at rest (OAuth tokens and the
// like) with AES-256-GCM, keyed by ZIZ_SECRET_KEY.
package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// ParseKey decodes ZIZ_SECRET_KEY: 32 raw bytes, base64-encoded (e.g. the
// output of `openssl rand -base64 32`). An empty string returns a nil key,
// which Encrypt/Decrypt reject — callers treat that as "encryption not configured".
func ParseKey(b64 string) ([]byte, error) {
	if b64 == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("not valid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("must decode to 32 bytes (AES-256), got %d", len(key))
	}
	return key, nil
}

// Encrypt returns base64(nonce || ciphertext) for plaintext under key.
func Encrypt(key, plaintext []byte) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt reverses Encrypt.
func Decrypt(key []byte, encoded string) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("not valid base64: %w", err)
	}
	n := gcm.NonceSize()
	if len(b) < n {
		return nil, errors.New("ciphertext too short")
	}
	return gcm.Open(nil, b[:n], b[n:], nil)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("crypt: ZIZ_SECRET_KEY is not configured (need 32 bytes, base64)")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
