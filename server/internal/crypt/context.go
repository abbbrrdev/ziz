package crypt

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

const v2Prefix = "ziz2:"

// EncryptContext uses an independent derived key for each stable store name.
func EncryptContext(master []byte, context string, plaintext []byte) (string, error) {
	key, err := contextKey(master, context)
	if err != nil {
		return "", err
	}
	value, err := Encrypt(key, plaintext)
	if err != nil {
		return "", err
	}
	return v2Prefix + value, nil
}

// DecryptContext reads versioned ciphertext or legacy unprefixed AES-GCM.
// A failure to authenticate a versioned ciphertext never triggers a fallback.
func DecryptContext(master []byte, context, encoded string) ([]byte, error) {
	if strings.HasPrefix(encoded, v2Prefix) {
		key, err := contextKey(master, context)
		if err != nil {
			return nil, err
		}
		return Decrypt(key, strings.TrimPrefix(encoded, v2Prefix))
	}
	if strings.Contains(encoded, ":") {
		return nil, errors.New("crypt: unsupported ciphertext version")
	}
	if err := RequireKey(master, context); err != nil {
		return nil, err
	}
	return Decrypt(master, encoded)
}

func contextKey(master []byte, context string) ([]byte, error) {
	if err := RequireKey(master, context); err != nil {
		return nil, err
	}
	if strings.TrimSpace(context) == "" {
		return nil, errors.New("crypt: empty storage context")
	}
	key, err := hkdf.Key(sha256.New, master, nil, "ziz/storage/v2/"+context, 32)
	if err != nil {
		return nil, fmt.Errorf("crypt: derive storage key: %w", err)
	}
	return key, nil
}
