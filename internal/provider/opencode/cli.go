package opencode

import (
	"errors"
	"strings"
)

// Version is the installed CLI version whose flags were checked for this adapter.
const Version = "2.5.1"

// RunArgs builds the argument vector for a new session on a private server.
// The caller owns process isolation, credentials, output limits, and teardown.
func RunArgs(model, prompt string) ([]string, error) {
	provider, name, ok := strings.Cut(model, "/")
	if !ok || provider == "" || name == "" || strings.ContainsAny(model, " \t\r\n\x00") ||
		strings.HasPrefix(provider, "-") || strings.Contains(name, "/") {
		return nil, errors.New("expected an explicit OpenCode provider/model")
	}
	if strings.TrimSpace(prompt) == "" || strings.ContainsRune(prompt, 0) {
		return nil, errors.New("expected a nonempty OpenCode prompt")
	}
	return []string{"run", "--standalone", "--archived", "--format", "json", "--model", model, "--", prompt}, nil
}
