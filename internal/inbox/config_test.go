package inbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateSourceConfiguration(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	config := filepath.Join(dir, "sources.json")
	if err := os.WriteFile(secret, []byte(strings.Repeat("synthetic-", 5)), 0600); err != nil {
		t.Fatal(err)
	}
	raw := `{"sources":[{"id":"00000000-0000-0000-0000-000000000044","project_id":"00000000-0000-0000-0000-000000000003","owner_id":"00000000-0000-0000-0000-000000000002","provider":"github","origin":"https://github.com","container_id":"123","secret_file":"` + secret + `"}]}`
	if err := os.WriteFile(config, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	sources, err := LoadSources(config)
	if err != nil || len(sources) != 1 {
		t.Fatalf("load: %v", err)
	}
	if err := os.Chmod(secret, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSources(config); err == nil {
		t.Fatal("public-readable secret accepted")
	}
}

func TestSignatureUsesExactBytes(t *testing.T) {
	if VerifySignature([]byte("payload"), "sha1=ignored", []byte(strings.Repeat("s", 40))) {
		t.Fatal("unsupported algorithm accepted")
	}
	if ValidDelivery("bad\nheader") || ValidDelivery("") {
		t.Fatal("invalid delivery accepted")
	}
}
