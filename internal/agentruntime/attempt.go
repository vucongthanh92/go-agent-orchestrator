package agentruntime

import "slices"

// Attempt is one trusted, already authorized request to run a role once.
// ID is the durable submission identity and must never be reused.
type Attempt struct {
	ID     string
	Prompt string
	// Files is the approved input. Text roles receive none.
	Files map[string][]byte
	// Writable lists the only paths a Developer may create, change or delete.
	Writable []string
}

// Stop is evidence from the sandbox manager. Agent output cannot set it.
type Stop struct {
	Confirmed   bool
	Quarantined bool
	Reason      string
	ContainerID string
}

// Change is one difference between the approved input and the exported files.
type Change struct {
	Path     string
	Contents []byte
	Deleted  bool
}

// Outcome of an attempt. Text and Changes are set only after a clean turn, a
// confirmed stop and a passed scope check.
type Outcome struct {
	Fingerprint string
	Session     string
	Events      []Event
	Text        string
	Changes     []Change
	Usage       *Usage
	Stop        Stop
}

// Outcome builds the host record. Finish and the scope check decide whether
// the caller may also use the text and the changes.
func (c *Collector) Outcome(stop Stop) Outcome {
	if stop.Confirmed {
		c.record(Line{Kind: StopObserved, Session: c.session, Text: stop.Reason})
	}
	return Outcome{Session: c.session, Events: slices.Clone(c.events), Usage: c.usage, Stop: stop}
}

// Text returns the assistant text collected so far.
func (c *Collector) Text() string { return c.text.String() }
