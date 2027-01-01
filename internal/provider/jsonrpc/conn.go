// Package jsonrpc is a bounded JSON-RPC 2.0 client for agents that speak
// newline-delimited JSON over stdio.
package jsonrpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
)

const (
	maxFrame = 1 << 20
	maxTotal = 32 << 20
)

// RemoteError is an error response from the agent.
type RemoteError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RemoteError) Error() string { return fmt.Sprintf("agent error %d: %s", e.Code, e.Message) }

// ErrClosed marks a stream that ended between two complete messages.
var ErrClosed = errors.New("agent stream ended")

// ErrRefused answers an agent request that the client does not support.
var ErrRefused = errors.New("method not supported by this client")

type message struct {
	Version string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RemoteError    `json:"error,omitempty"`
}

type frame struct {
	message message
	err     error
}

// Conn is used by one goroutine. Handlers run on that goroutine while it waits
// for a response, so they need no locking and give natural backpressure.
type Conn struct {
	// Version is "2.0", or empty for the Codex App Server dialect, which omits it.
	Version string
	// Notify handles notifications. An error ends the wait.
	Notify func(method string, params json.RawMessage) error
	// Serve answers agent requests. Nil refuses all of them.
	Serve func(method string, params json.RawMessage) (any, error)

	out     io.Writer
	frames  chan frame
	closed  chan struct{}
	next    int
	pending map[int]bool
}

func New(in io.Reader, out io.Writer, version string) *Conn {
	c := &Conn{Version: version, out: out, frames: make(chan frame), closed: make(chan struct{}), pending: map[int]bool{}}
	go c.read(in)
	return c
}

// Close releases the reader goroutine once the input also ends. The caller
// owns and closes the streams.
func (c *Conn) Close() { close(c.closed) }

func (c *Conn) read(in io.Reader) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), maxFrame)
	total := 0
	for scanner.Scan() {
		total += len(scanner.Bytes())
		var f frame
		if total > maxTotal {
			f.err = agentruntime.Fail(agentruntime.OutputLimit, "agent sent too much data")
		} else if json.Unmarshal(scanner.Bytes(), &f.message) != nil || f.message.Version != c.Version {
			f.err = agentruntime.Fail(agentruntime.ProtocolError, "malformed agent message")
		}
		if !c.deliver(f) || f.err != nil {
			return
		}
	}
	err := errors.Join(agentruntime.Fail(agentruntime.ProtocolError, "agent closed the connection"), ErrClosed)
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		err = agentruntime.Fail(agentruntime.OutputLimit, "agent message is too large")
	}
	c.deliver(frame{err: err})
}

func (c *Conn) deliver(f frame) bool {
	select {
	case c.frames <- f:
		return true
	case <-c.closed:
		return false
	}
}

// write gives up at the deadline even if the agent stopped reading its stdin.
func (c *Conn) write(ctx context.Context, m message) error {
	m.Version = c.Version
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		_, err := c.out.Write(append(raw, '\n'))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			return agentruntime.Fail(agentruntime.ProtocolError, "agent stopped reading")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func encode(value any) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	return json.Marshal(value)
}

// Send notifies the agent without expecting an answer.
func (c *Conn) Send(ctx context.Context, method string, params any) error {
	raw, err := encode(params)
	if err != nil {
		return err
	}
	return c.write(ctx, message{Method: method, Params: raw})
}

// Start sends a request and returns the ID to pass to Await.
func (c *Conn) Start(ctx context.Context, method string, params any) (int, error) {
	raw, err := encode(params)
	if err != nil {
		return 0, err
	}
	c.next++
	id := c.next
	c.pending[id] = true
	return id, c.write(ctx, message{ID: json.RawMessage(fmt.Sprint(id)), Method: method, Params: raw})
}

// Call sends a request and waits for its response.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	id, err := c.Start(ctx, method, params)
	if err != nil {
		return err
	}
	return c.Await(ctx, id, result)
}

// Await handles incoming messages until the response to id arrives.
func (c *Conn) Await(ctx context.Context, id int, result any) error {
	for {
		m, err := c.receive(ctx)
		if err != nil {
			return err
		}
		answered, err := c.dispatch(ctx, m)
		if err != nil {
			return err
		}
		if answered != id {
			continue
		}
		if m.Error != nil {
			return errors.Join(agentruntime.Fail(agentruntime.ProviderError, "agent rejected the request"), m.Error)
		}
		if result != nil && (len(m.Result) == 0 || json.Unmarshal(m.Result, result) != nil) {
			return agentruntime.Fail(agentruntime.ProtocolError, "unexpected agent response")
		}
		return nil
	}
}

// Until handles incoming messages until done reports true.
func (c *Conn) Until(ctx context.Context, done func() bool) error {
	for !done() {
		m, err := c.receive(ctx)
		if err != nil {
			return err
		}
		if _, err := c.dispatch(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (c *Conn) receive(ctx context.Context) (message, error) {
	if err := ctx.Err(); err != nil {
		return message{}, err
	}
	select {
	case <-ctx.Done():
		return message{}, ctx.Err()
	case f := <-c.frames:
		return f.message, f.err
	}
}

// dispatch returns the ID of an answered request, or 0.
func (c *Conn) dispatch(ctx context.Context, m message) (int, error) {
	hasID := len(m.ID) != 0 && !bytes.Equal(m.ID, []byte("null"))
	switch {
	case m.Method != "" && !hasID:
		if c.Notify == nil {
			return 0, nil
		}
		return 0, c.Notify(m.Method, m.Params)
	case m.Method != "":
		return 0, c.answer(ctx, m)
	case hasID:
		var id int
		if json.Unmarshal(m.ID, &id) != nil || !c.pending[id] || (m.Error == nil) == (len(m.Result) == 0) {
			return 0, agentruntime.Fail(agentruntime.ProtocolError, "unexpected agent response")
		}
		delete(c.pending, id)
		return id, nil
	default:
		return 0, agentruntime.Fail(agentruntime.ProtocolError, "malformed agent message")
	}
}

func (c *Conn) answer(ctx context.Context, m message) error {
	reply := message{ID: m.ID}
	err := ErrRefused
	var value any
	if c.Serve != nil {
		value, err = c.Serve(m.Method, m.Params)
	}
	switch {
	case errors.Is(err, ErrRefused):
		reply.Error = &RemoteError{Code: -32601, Message: ErrRefused.Error()}
	case err != nil:
		return err
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		reply.Result = raw
	}
	return c.write(ctx, reply)
}
