package agentruntime

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

type Kind string

const (
	Started         Kind = "started"
	TextDelta       Kind = "text_delta"
	ToolRequested   Kind = "tool_requested"
	ToolRefused     Kind = "tool_denied"
	ToolStarted     Kind = "tool_started"
	ToolFinished    Kind = "tool_finished"
	UsageReported   Kind = "usage"
	Warning         Kind = "warning"
	CancelRequested Kind = "cancel_requested"
	TurnFinished    Kind = "turn_finished"
	Failed          Kind = "error"
	// StopObserved is recorded by the host from sandbox evidence. A workload
	// that sends it violates the protocol.
	StopObserved Kind = "stop_observed"
)

const (
	MaxLine   = 64 << 10
	MaxEvents = 4096
	MaxText   = 256 << 10
)

// Usage holds provider-reported tokens. A nil *Usage means unknown, not zero.
type Usage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

// Line is one workload message. It has no attempt, role, sequence or time
// because the workload is not trusted to state them.
type Line struct {
	Kind    Kind   `json:"kind"`
	Session string `json:"session,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Text    string `json:"text,omitempty"`
	Code    Code   `json:"code,omitempty"`
	Usage   *Usage `json:"usage,omitempty"`
}

// Event is a line after the host has bound it to an attempt.
type Event struct {
	AttemptID string     `json:"attempt_id"`
	Role      agent.Role `json:"role"`
	Seq       int        `json:"seq"`
	At        time.Time  `json:"at"`
	Line
}

// Collector decodes a bounded JSON-lines stream from one workload. After the
// first violation it ignores further output and keeps the error.
type Collector struct {
	attempt string
	role    agent.Role
	now     func() time.Time
	emit    func(Event)

	buffer  []byte
	events  []Event
	session string
	text    strings.Builder
	usage   *Usage
	done    bool
	failure Code
	err     error
}

func NewCollector(attempt string, role agent.Role, now func() time.Time, emit func(Event)) *Collector {
	if now == nil {
		now = time.Now
	}
	return &Collector{attempt: attempt, role: role, now: now, emit: emit}
}

// Consume accepts the next stdout bytes and reports whether the stream is
// still valid. It is not safe for concurrent use.
func (c *Collector) Consume(data []byte) bool {
	if c.err != nil {
		return false
	}
	c.buffer = append(c.buffer, data...)
	for {
		end := bytes.IndexByte(c.buffer, '\n')
		if end > MaxLine || (end < 0 && len(c.buffer) > MaxLine) {
			c.err = Fail(OutputLimit, "runtime event is too large")
			return false
		}
		if end < 0 {
			return true
		}
		line := c.buffer[:end]
		c.buffer = c.buffer[end+1:]
		if c.err = c.accept(line); c.err != nil {
			return false
		}
	}
}

func (c *Collector) accept(raw []byte) error {
	var line Line
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !utf8.Valid(raw) || decoder.Decode(&line) != nil || decoder.More() {
		return Fail(ProtocolError, "malformed runtime event")
	}
	if len(c.events) >= MaxEvents {
		return Fail(OutputLimit, "too many runtime events")
	}
	if c.done {
		return Fail(ProtocolError, "event after the end of the turn")
	}
	first := len(c.events) == 0
	// An adapter that cannot start its runtime may report only the error.
	if first != (line.Kind == Started) && !(first && line.Kind == Failed) {
		return Fail(ProtocolError, "turn must start exactly once")
	}
	if line.Kind == Started {
		if line.Session == "" || len(line.Session) > 256 {
			return Fail(ProtocolError, "missing session identity")
		}
		c.session = line.Session
	} else if line.Session != c.session {
		return Fail(ProtocolError, "event belongs to another session")
	}
	switch line.Kind {
	case Started, ToolRequested, ToolRefused, Warning, CancelRequested:
	case ToolStarted, ToolFinished:
		if c.role != agent.Developer {
			return Fail(ToolDenied, "text role executed a tool")
		}
	case TextDelta:
		if c.text.Len()+len(line.Text) > MaxText {
			return Fail(OutputLimit, "runtime text is too large")
		}
		c.text.WriteString(line.Text)
	case UsageReported:
		if line.Usage == nil || line.Usage.InputTokens < 0 || line.Usage.OutputTokens < 0 {
			return Fail(ProtocolError, "invalid usage")
		}
		// Runtimes report running totals, so a repeat replaces the value.
		c.usage = line.Usage
	case TurnFinished:
		c.done = true
	case Failed:
		c.done = true
		c.failure = line.Code
	default:
		return Fail(ProtocolError, "unknown event kind")
	}
	c.record(line)
	return nil
}

func (c *Collector) record(line Line) {
	event := Event{AttemptID: c.attempt, Role: c.role, Seq: len(c.events) + 1, At: c.now().UTC(), Line: line}
	c.events = append(c.events, event)
	if c.emit != nil {
		c.emit(event)
	}
}

// Err returns the first stream violation.
func (c *Collector) Err() error { return c.err }

// Finish checks that the turn ended cleanly. An exit code alone is never enough.
func (c *Collector) Finish() error {
	if c.err != nil {
		return c.err
	}
	if len(c.buffer) != 0 || !c.done {
		return Fail(ProtocolError, "runtime output ended before the turn finished")
	}
	switch c.failure {
	case "":
		if c.events[len(c.events)-1].Kind == Failed {
			return Fail(ProviderError, "runtime reported an unclassified error")
		}
		return nil
	case Timeout, ToolDenied, UnsupportedRuntime, CapabilityMismatch, ProtocolError, OutputLimit:
		return Fail(c.failure, "reported by the runtime adapter")
	default:
		// The workload cannot claim a stop result or invent a code.
		return Fail(ProviderError, "runtime reported an error")
	}
}
