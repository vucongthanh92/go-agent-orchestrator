//go:build linux

package cli

import (
	"context"
	"errors"
)

func claudeAccessToken(context.Context) (string, error) {
	return "", errors.New("Claude keychain credential bridge requires macOS")
}
