package auth

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVaultAuthenticatesPurposeAndCiphertext(t *testing.T) {
	v, err := NewVault(bytes.Repeat([]byte{42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	first, err := v.Seal("synthetic-token", "github:user-a")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := v.Seal("synthetic-token", "github:user-a")
	if bytes.Equal(first, second) || bytes.Contains(first, []byte("synthetic-token")) {
		t.Fatal("nonce reuse or plaintext credential")
	}
	if value, err := v.Open(first, "github:user-a"); err != nil || value != "synthetic-token" {
		t.Fatal("roundtrip failed")
	}
	if _, err := v.Open(first, "github:user-b"); err == nil {
		t.Fatal("cross-user credential accepted")
	}
	first[len(first)-1] ^= 1
	if _, err := v.Open(first, "github:user-a"); err == nil {
		t.Fatal("tampering accepted")
	}
	for _, raw := range [][]byte{nil, []byte("short")} {
		if _, err := v.Open(raw, "github:user-a"); err == nil {
			t.Fatal("invalid credential accepted")
		}
	}
}
func TestPrivateKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(strings.Repeat("2a", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVault(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVault(path); err == nil {
		t.Fatal("public key file accepted")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVault(link); err == nil {
		t.Fatal("symlink accepted")
	}
}
