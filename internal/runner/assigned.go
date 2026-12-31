package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

// AssignedDeveloper executes a pinned, credential-free, network-disabled image.
// Files/Argv come from trusted composition, never issue/model text. Native online
// coding requires a separately approved credential proxy; no credential mount.
type AssignedDeveloper struct {
	Executor SandboxExecutor
	Files    map[string][]byte
	Argv     []string
	JobID    string // Optional durable operation ID from trusted composition.
}

func (d AssignedDeveloper) Preflight(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.Executor == nil || len(d.Argv) == 0 || d.Files["credit.go"] == nil {
		return errors.New("invalid isolated developer")
	}
	return nil
}
func (d AssignedDeveloper) Develop(ctx context.Context, _ agent.AssignedAgent, prompt string) (agent.Generation, error) {
	result := agent.Generation{Stopped: true}
	if err := d.Preflight(ctx); err != nil {
		return result, err
	}
	files := map[string][]byte{}
	for name, body := range d.Files {
		files[name] = append([]byte(nil), body...)
	}
	files["task-prompt.txt"] = []byte(prompt)
	jobID := d.JobID
	if jobID == "" {
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return result, err
		}
		jobID = "developer-" + hex.EncodeToString(nonce)
	}
	executed, err := d.Executor.Run(ctx, sandbox.Job{ID: jobID, Files: files, Argv: d.Argv})
	result.Stopped = executed.Stopped && !executed.Quarantined && !errors.Is(err, sandbox.ErrStopUnconfirmed)
	result.SessionID = executed.JobID
	if !result.Stopped {
		return result, errors.Join(sandbox.ErrStopUnconfirmed, err)
	}
	if err != nil {
		return result, err
	}
	if len(files) != len(executed.Files) {
		return result, errors.New("developer changed workspace outside credit.go")
	}
	for name, body := range files {
		if name != "credit.go" && !reflect.DeepEqual(body, executed.Files[name]) {
			return result, errors.New("developer changed frozen input")
		}
	}
	source, ok := executed.Files["credit.go"]
	if !ok || len(source) > 16<<10 {
		return result, errors.New("developer candidate missing")
	}
	raw, _ := json.Marshal(map[string]string{"source": string(source)})
	result.Text = string(raw)
	return result, nil
}
