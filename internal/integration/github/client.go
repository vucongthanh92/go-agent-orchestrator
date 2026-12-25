package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
)

type API interface {
	Call(context.Context, string, string, any, any) error
}

// CLI uses an existing GitHub CLI login in the trusted publisher process.
type CLI struct{ Binary string }

func (c CLI) Call(ctx context.Context, method, path string, input, output any) error {
	args := []string{"api", "--hostname", "github.com", "--method", method, path}
	var data []byte
	if input != nil {
		var err error
		data, err = json.Marshal(input)
		if err != nil {
			return err
		}
		args = append(args, "--input", "-")
	}
	cmd := exec.CommandContext(ctx, c.Binary, args...)
	cmd.Stdin = bytes.NewReader(data)
	result, err := cmd.Output()
	if err != nil {
		return errors.New("GitHub request failed; reconcile before retry")
	}
	if output != nil {
		return json.Unmarshal(result, output)
	}
	return nil
}
