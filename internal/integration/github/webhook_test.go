package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestIssueWebhook(t *testing.T) {
	secret := []byte("synthetic-webhook-secret-0123456789")
	body := []byte(`{"action":"labeled","repository":{"full_name":"test/repo"},"sender":{"login":"owner"},"issue":{"number":1,"updated_at":"revision"},"label":{"name":"agent-ready"}}`)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if _, err := ValidateIssue(body, signature, secret, "test/repo", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateIssue(body, signature, secret, "test/repo", "other"); err == nil {
		t.Fatal("unauthorized sender accepted")
	}
	if _, err := ValidateIssue(append(body, ' '), signature, secret, "test/repo", "owner"); err == nil {
		t.Fatal("tampered payload accepted")
	}
}
