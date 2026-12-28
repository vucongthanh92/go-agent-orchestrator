package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

// Vault seals server-only credentials. The key lives outside the repository and runner.
type Vault struct{ aead cipher.AEAD }

func NewVault(key []byte) (*Vault, error) {
	if len(key) != 32 {
		return nil, errors.New("credential key must contain 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Vault{aead}, nil
}
func LoadVault(path string) (*Vault, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("credential key requires a private regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("credential key unavailable")
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, errors.New("invalid credential key encoding")
	}
	return NewVault(key)
}
func (v *Vault) Seal(value, purpose string) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return v.aead.Seal(nonce, nonce, []byte(value), []byte(purpose)), nil
}
func (v *Vault) Open(data []byte, purpose string) (string, error) {
	n := v.aead.NonceSize()
	if len(data) < n {
		return "", errors.New("invalid sealed credential")
	}
	plain, err := v.aead.Open(nil, data[:n], data[n:], []byte(purpose))
	if err != nil {
		return "", errors.New("credential authentication failed")
	}
	return string(plain), nil
}
