//go:build darwin || linux

package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/jsonrpc"
)

// AppServer runs one Codex turn through `codex app-server`. It is executed by
// the bridge inside the sandbox, never by the control plane.
type AppServer struct {
	Binary    string
	Version   string
	Role      agent.Role
	Model     string
	Endpoint  string // loopback Responses endpoint
	Workspace string
	Prompt    string
}

const interruptGrace = 2 * time.Second

func (a AppServer) check() error {
	u, err := url.Parse(a.Endpoint)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "invalid model endpoint")
	}
	addr, err := netip.ParseAddrPort(u.Host)
	if err != nil || !addr.Addr().IsLoopback() {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "model endpoint must be loopback")
	}
	if !filepath.IsAbs(a.Binary) || !filepath.IsAbs(a.Workspace) || !cli.Identifier(a.Model) || a.Prompt == "" {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "incomplete App Server configuration")
	}
	return nil
}

// config disables everything that is not needed for one isolated turn. Only the
// Developer keeps the shell tool. A Text role must see an empty tool catalog.
func (a AppServer) config() string {
	return fmt.Sprintf(`model = %q
model_provider = "gao"
approval_policy = "never"
web_search = "disabled"
[model_providers.gao]
name = "gao"
base_url = %q
request_max_retries = 0
stream_max_retries = 0
[agents]
enabled = false
[features]
shell_tool = %t
view_image = false
goals = false
send_message_to_user_async = false
memories = false
hooks = false
plugins = false
apps = false
[tools.experimental_request_user_input]
enabled = false
`, a.Model, a.Endpoint, a.Role == agent.Developer)
}

// policy tells Codex that the container is its sandbox. Codex then skips
// Bubblewrap. This setting enforces nothing: the sandbox manager does.
func (a AppServer) policy() map[string]any {
	if a.Role == agent.Developer {
		return map[string]any{"type": "externalSandbox", "networkAccess": "restricted"}
	}
	return map[string]any{"type": "readOnly", "networkAccess": false}
}

// Run reports events and returns a classified error if the turn did not
// complete. The process group is always killed before Run returns.
func (a AppServer) Run(ctx context.Context, report *agentruntime.Reporter) error {
	if err := a.check(); err != nil {
		return err
	}
	home, err := os.MkdirTemp("", "codex-home-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	env := []string{"HOME=" + home, "CODEX_HOME=" + home, "PATH=/usr/local/bin:/usr/bin:/bin", "RUST_LOG=error"}
	if err := a.preflight(ctx, env); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(a.config()), 0600); err != nil {
		return err
	}

	// The process outlives ctx briefly so an expired turn can be interrupted.
	cmd := exec.Command(a.Binary, "app-server", "--listen", "stdio://")
	cmd.Dir, cmd.Env, cmd.Stderr = a.Workspace, env, io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "App Server did not start")
	}
	exited := make(chan struct{})
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = in.Close()
		_ = out.Close()
		select {
		case <-exited:
		default:
			_ = cmd.Wait()
		}
	}()

	t := &turn{AppServer: a, report: report, conn: jsonrpc.New(out, in, "")}
	defer t.conn.Close()
	t.conn.Notify, t.conn.Serve = t.notify, t.serve
	if err := t.run(ctx); err != nil {
		return t.expired(ctx, err)
	}
	// A clean turn also needs a clean exit after stdin closes.
	if err := in.Close(); err != nil {
		return err
	}
	stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := t.conn.Until(stopCtx, func() bool { return false }); stopCtx.Err() != nil {
		return agentruntime.Fail(agentruntime.ExecutionFailed, "App Server did not exit after the turn")
	} else if !errors.Is(err, jsonrpc.ErrClosed) {
		return err
	}
	err = cmd.Wait()
	close(exited)
	if err != nil {
		return agentruntime.Fail(agentruntime.ExecutionFailed, "App Server exited with an error")
	}
	return report.Send(agentruntime.Line{Kind: agentruntime.TurnFinished})
}

func (a AppServer) preflight(ctx context.Context, env []string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.Binary, "--version")
	cmd.Env = env
	version, err := cmd.Output()
	if err != nil || string(bytes.TrimSpace(version)) != "codex-cli "+a.Version {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "Codex binary does not match the pinned version")
	}
	return nil
}

type turn struct {
	AppServer
	conn       *jsonrpc.Conn
	report     *agentruntime.Reporter
	thread, id string
	status     string
	failed     bool
	streamed   bool // the current agent message arrived as deltas
}

func (t *turn) run(ctx context.Context) error {
	if err := t.conn.Call(ctx, "initialize", map[string]any{
		"clientInfo": map[string]string{"name": "go-agent-orchestrator", "version": "1"}, "capabilities": nil}, nil); err != nil {
		return err
	}
	if err := t.conn.Send(ctx, "initialized", nil); err != nil {
		return err
	}
	var started struct{ Thread struct{ ID string } }
	if err := t.conn.Call(ctx, "thread/start", map[string]any{"cwd": t.Workspace, "model": t.Model, "modelProvider": "gao",
		"approvalPolicy": "never", "sandbox": "read-only", "ephemeral": true}, &started); err != nil {
		return err
	}
	if started.Thread.ID == "" {
		return agentruntime.Fail(agentruntime.ProtocolError, "App Server returned no thread")
	}
	t.thread = started.Thread.ID
	if err := t.report.Start(t.thread); err != nil {
		return err
	}
	var accepted struct{ Turn struct{ ID string } }
	if err := t.conn.Call(ctx, "turn/start", map[string]any{"threadId": t.thread, "sandboxPolicy": t.policy(),
		"input": []map[string]any{{"type": "text", "text": t.Prompt, "text_elements": []any{}}}}, &accepted); err != nil {
		return err
	}
	if accepted.Turn.ID == "" || (t.id != "" && t.id != accepted.Turn.ID) {
		return agentruntime.Fail(agentruntime.ProtocolError, "App Server returned no matching turn")
	}
	t.id = accepted.Turn.ID
	if err := t.conn.Until(ctx, func() bool { return t.status != "" }); err != nil {
		return err
	}
	if t.status != "completed" || t.failed {
		return agentruntime.Fail(agentruntime.ProviderError, "turn did not complete")
	}
	return nil
}

// expired interrupts a turn that ran out of time. The interrupt is a courtesy:
// the process group is killed in any case.
func (t *turn) expired(ctx context.Context, err error) error {
	if ctx.Err() == nil {
		return err
	}
	if t.id != "" {
		grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptGrace)
		defer cancel()
		_ = t.report.Send(agentruntime.Line{Kind: agentruntime.CancelRequested})
		_ = t.conn.Call(grace, "turn/interrupt", map[string]string{"threadId": t.thread, "turnId": t.id}, nil)
	}
	code := agentruntime.Cancelled
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code = agentruntime.Timeout
	}
	return agentruntime.Fail(code, "App Server turn ended early")
}

// toolItems are thread items that execute something.
var toolItems = map[string]bool{"commandExecution": true, "fileChange": true, "mcpToolCall": true, "dynamicToolCall": true,
	"collabAgentToolCall": true, "subAgentActivity": true, "webSearch": true, "imageView": true, "imageGeneration": true}

func (t *turn) notify(method string, params json.RawMessage) error {
	switch method {
	case "turn/started", "turn/completed", "item/started", "item/completed", "item/agentMessage/delta", "thread/tokenUsage/updated", "error":
	default:
		return nil // other notifications carry no authority
	}
	var n struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		Delta    string `json:"delta"`
		Turn     struct{ ID, Status string }
		Item     struct{ Type, Status, Text string }
		// TokenUsage is a running total for the thread, which has one turn.
		TokenUsage struct {
			Total struct{ InputTokens, OutputTokens int64 }
		}
		WillRetry bool `json:"willRetry"`
	}
	if json.Unmarshal(params, &n) != nil {
		return agentruntime.Fail(agentruntime.ProtocolError, "malformed App Server notification")
	}
	if n.TurnID == "" {
		n.TurnID = n.Turn.ID
	}
	if t.id == "" {
		t.id = n.TurnID // events may precede the turn/start response
	}
	if t.thread == "" || n.ThreadID != t.thread || n.TurnID != t.id {
		return agentruntime.Fail(agentruntime.ProtocolError, "notification belongs to another turn")
	}
	switch method {
	case "turn/completed":
		t.status = n.Turn.Status
	case "item/agentMessage/delta":
		t.streamed = true
		return t.report.Send(agentruntime.Line{Kind: agentruntime.TextDelta, Text: n.Delta})
	case "thread/tokenUsage/updated":
		return t.report.Send(agentruntime.Line{Kind: agentruntime.UsageReported,
			Usage: &agentruntime.Usage{InputTokens: n.TokenUsage.Total.InputTokens, OutputTokens: n.TokenUsage.Total.OutputTokens}})
	case "error":
		t.failed = t.failed || !n.WillRetry
		return t.report.Send(agentruntime.Line{Kind: agentruntime.Warning, Text: "provider error"})
	case "item/started", "item/completed":
		if n.Item.Type == "agentMessage" && method == "item/completed" {
			streamed := t.streamed
			t.streamed = false
			if streamed || n.Item.Text == "" {
				return nil
			}
			return t.report.Send(agentruntime.Line{Kind: agentruntime.TextDelta, Text: n.Item.Text})
		}
		if !toolItems[n.Item.Type] {
			return nil
		}
		kind := agentruntime.ToolStarted
		if method == "item/completed" {
			kind = agentruntime.ToolFinished
			if strings.EqualFold(n.Item.Status, "declined") {
				kind = agentruntime.ToolRefused
			}
		}
		return t.report.Send(agentruntime.Line{Kind: kind, Tool: n.Item.Type})
	}
	return nil
}

// serve refuses approval and elicitation requests. The role policy is fixed
// before launch, so nothing may be granted during a turn.
func (t *turn) serve(method string, _ json.RawMessage) (any, error) {
	if err := t.report.Send(agentruntime.Line{Kind: agentruntime.ToolRefused, Tool: method}); err != nil {
		return nil, err
	}
	return nil, jsonrpc.ErrRefused
}
