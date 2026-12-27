//go:build darwin

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"os/user"
	"time"
)

// Only the existing Claude CLI login item is read, never the whole keychain.
// The access token stays in memory and the child's scrubbed environment. Refresh
// tokens are never exported, and no keychain write/login operation is performed.
func claudeAccessToken(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	accounts := []string{"claude-code-user"}
	if current, err := user.Current(); err == nil && current.Username != "claude-code-user" {
		accounts = append(accounts, current.Username)
	}
	for _, account := range accounts {
		cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", "Claude Code-credentials", "-a", account, "-w")
		out := &nativeBuffer{limit: 64 << 10, cancel: cancel}
		cmd.Stdout = out
		cmd.Stderr = io.Discard
		if cmd.Run() == nil && !out.exceeded {
			return parseClaudeAccessToken(out.buf.Bytes(), time.Now())
		}
	}
	return "", errors.New("Claude login credential unavailable to isolated helper")
}
func parseClaudeAccessToken(raw []byte, now time.Time) (string, error) {
	var value struct {
		OAuth struct {
			Token   string `json:"accessToken"`
			Expires int64  `json:"expiresAt"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(raw, &value) != nil || value.OAuth.Token == "" || value.OAuth.Expires < now.Add(time.Minute).UnixMilli() {
		return "", errors.New("Claude access token unavailable or near expiry; refresh through the owner CLI")
	}
	return value.OAuth.Token, nil
}
