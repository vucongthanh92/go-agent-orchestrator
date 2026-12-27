//go:build darwin

package cli

import (
	"testing"
	"time"
)

func TestAccessTokenBridgeDoesNotExportRefreshToken(t *testing.T) {
	now := time.Unix(1, 0)
	token, err := parseClaudeAccessToken([]byte(`{"claudeAiOauth":{"accessToken":"synthetic-access","refreshToken":"synthetic-refresh","expiresAt":999999}}`), now)
	if err != nil || token != "synthetic-access" {
		t.Fatal("access credential missing")
	}
	if _, err := parseClaudeAccessToken([]byte(`{"claudeAiOauth":{"accessToken":"synthetic-access","expiresAt":1}}`), now); err == nil {
		t.Fatal("expired credential accepted")
	}
}
