// Package acp is a minimal Agent Client Protocol v1 client for one prompt in
// one fresh session. ACP is a transport. It does not sandbox the agent, and a
// cancelled turn does not prove that the process stopped.
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/jsonrpc"
)

// ProtocolVersion is the only ACP major version this client accepts.
const ProtocolVersion = 1

type Config struct {
	Workspace string
	Prompt    string
	// Allow applies the immutable role policy to a tool kind such as "edit".
	// Nil denies every request.
	Allow func(toolKind string) bool
	// CancelGrace bounds the wait for the agent to acknowledge a cancel.
	CancelGrace time.Duration
}

type client struct {
	cfg        Config
	conn       *jsonrpc.Conn
	report     *agentruntime.Reporter
	session    string
	cancelling bool
	tools      map[string]string // tool call ID -> last reported status
}

// Run drives one turn. The caller owns the process, reports a returned error
// and must still stop the process and confirm it.
func Run(ctx context.Context, in io.Reader, out io.Writer, cfg Config, report *agentruntime.Reporter) error {
	if !filepath.IsAbs(cfg.Workspace) || cfg.Prompt == "" {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "ACP needs an absolute workspace and a prompt")
	}
	c := &client{cfg: cfg, conn: jsonrpc.New(in, out, "2.0"), report: report, tools: map[string]string{}}
	defer c.conn.Close()
	c.conn.Notify, c.conn.Serve = c.notify, c.serve
	return expired(ctx, c.run(ctx))
}

func (c *client) run(ctx context.Context) error {
	var hello struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	// Filesystem and terminal access are not offered, so the agent must work
	// inside its own sandboxed workspace.
	if err := c.conn.Call(ctx, "initialize", map[string]any{
		"protocolVersion":    ProtocolVersion,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]string{"name": "go-agent-orchestrator", "version": "1"},
	}, &hello); err != nil {
		return err
	}
	if hello.ProtocolVersion != ProtocolVersion {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "agent does not speak ACP v1")
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := c.conn.Call(ctx, "session/new", map[string]any{"cwd": c.cfg.Workspace, "mcpServers": []any{}}, &created); err != nil {
		return err
	}
	if created.SessionID == "" {
		return agentruntime.Fail(agentruntime.ProtocolError, "agent returned no session")
	}
	c.session = created.SessionID
	if err := c.report.Start(c.session); err != nil {
		return err
	}
	turn, err := c.conn.Start(ctx, "session/prompt", map[string]any{
		"sessionId": c.session, "prompt": []map[string]string{{"type": "text", "text": c.cfg.Prompt}},
	})
	if err != nil {
		return err
	}
	var answer struct {
		StopReason string `json:"stopReason"`
	}
	err = c.conn.Await(ctx, turn, &answer)
	if err != nil && ctx.Err() != nil {
		return errors.Join(ctx.Err(), c.cancel(ctx, turn))
	}
	if err != nil {
		return err
	}
	if answer.StopReason != "end_turn" {
		return agentruntime.Fail(agentruntime.ProviderError, "turn did not complete")
	}
	return c.report.Send(agentruntime.Line{Kind: agentruntime.TurnFinished})
}

// cancel asks the agent to stop. Whatever it answers, the caller still has to
// stop the sandbox.
func (c *client) cancel(ctx context.Context, turn int) error {
	c.cancelling = true
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), max(c.cfg.CancelGrace, time.Millisecond))
	defer done()
	if err := c.report.Send(agentruntime.Line{Kind: agentruntime.CancelRequested}); err != nil {
		return err
	}
	if err := c.conn.Send(ctx, "session/cancel", map[string]string{"sessionId": c.session}); err != nil {
		return err
	}
	return c.conn.Await(ctx, turn, nil)
}

func expired(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errors.Join(agentruntime.Fail(agentruntime.Timeout, "turn deadline passed"), err)
	case ctx.Err() != nil:
		return errors.Join(agentruntime.Fail(agentruntime.Cancelled, "turn was cancelled"), err)
	default:
		return err
	}
}

func (c *client) inSession(id string) error {
	if c.session == "" || id != c.session {
		return agentruntime.Fail(agentruntime.ProtocolError, "message belongs to another session")
	}
	return nil
}

func (c *client) notify(method string, params json.RawMessage) error {
	if method != "session/update" {
		return nil // optional extensions carry no authority
	}
	var n struct {
		SessionID string `json:"sessionId"`
		Update    struct {
			Kind       string          `json:"sessionUpdate"`
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"toolCallId"`
			ToolKind   string          `json:"kind"`
			Status     string          `json:"status"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil {
		return agentruntime.Fail(agentruntime.ProtocolError, "malformed session update")
	}
	if err := c.inSession(n.SessionID); err != nil {
		return err
	}
	switch n.Update.Kind {
	case "agent_message_chunk":
		var content struct{ Type, Text string }
		if json.Unmarshal(n.Update.Content, &content) != nil {
			return agentruntime.Fail(agentruntime.ProtocolError, "malformed message chunk")
		}
		if content.Type != "text" {
			return c.report.Send(agentruntime.Line{Kind: agentruntime.Warning, Text: "ignored non-text content"})
		}
		return c.report.Send(agentruntime.Line{Kind: agentruntime.TextDelta, Text: content.Text})
	case "tool_call", "tool_call_update":
		return c.tool(n.Update.ToolCallID, n.Update.ToolKind, n.Update.Status)
	}
	return nil
}

// tool reports each step once and keeps the order requested, started, finished
// even when the agent skips a status.
func (c *client) tool(id, kind, status string) error {
	if id == "" {
		return agentruntime.Fail(agentruntime.ProtocolError, "tool call without an ID")
	}
	send := func(event agentruntime.Kind) error {
		return c.report.Send(agentruntime.Line{Kind: event, Tool: kind})
	}
	last, known := c.tools[id]
	if !known {
		last = "pending"
		if err := send(agentruntime.ToolRequested); err != nil {
			return err
		}
	}
	finished := status == "completed" || status == "failed"
	if last == "pending" && (status == "in_progress" || finished) {
		last = "in_progress"
		if err := send(agentruntime.ToolStarted); err != nil {
			return err
		}
	}
	if last == "in_progress" && finished {
		last = status
		if err := send(agentruntime.ToolFinished); err != nil {
			return err
		}
	}
	c.tools[id] = last
	return nil
}

func (c *client) serve(method string, params json.RawMessage) (any, error) {
	if method != "session/request_permission" {
		if err := c.report.Send(agentruntime.Line{Kind: agentruntime.Warning, Text: "refused client method"}); err != nil {
			return nil, err
		}
		return nil, jsonrpc.ErrRefused
	}
	var request struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			Kind string `json:"kind"`
		} `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	if json.Unmarshal(params, &request) != nil {
		return nil, agentruntime.Fail(agentruntime.ProtocolError, "malformed permission request")
	}
	if err := c.inSession(request.SessionID); err != nil {
		return nil, err
	}
	// Never choose allow_always: an answer covers one request only.
	want, denied := []string{"reject_once", "reject_always"}, true
	if !c.cancelling && c.cfg.Allow != nil && c.cfg.Allow(request.ToolCall.Kind) {
		want = []string{"allow_once"}
	}
	outcome := map[string]string{"outcome": "cancelled"}
	if !c.cancelling {
	choose:
		for _, kind := range want {
			for _, option := range request.Options {
				if option.Kind == kind && option.ID != "" {
					outcome = map[string]string{"outcome": "selected", "optionId": option.ID}
					denied = kind != "allow_once"
					break choose
				}
			}
		}
	}
	if denied {
		if err := c.report.Send(agentruntime.Line{Kind: agentruntime.ToolRefused, Tool: request.ToolCall.Kind}); err != nil {
			return nil, err
		}
	}
	return map[string]any{"outcome": outcome}, nil
}
