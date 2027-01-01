package agentruntime

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

// Reporter writes workload lines from inside the sandbox. It keeps the session
// ID so protocol clients cannot mix sessions.
type Reporter struct {
	out     io.Writer
	session string
}

func NewReporter(out io.Writer) *Reporter { return &Reporter{out: out} }

func (r *Reporter) Start(session string) error {
	r.session = session
	return r.Send(Line{Kind: Started})
}

// Send splits long text so that an escaped line stays under MaxLine.
func (r *Reporter) Send(line Line) error {
	const chunk = 8 << 10
	line.Session = r.session
	line.Text = strings.ToValidUTF8(line.Text, "\uFFFD")
	for {
		rest := ""
		if len(line.Text) > chunk {
			cut := chunk
			for !utf8.RuneStart(line.Text[cut]) {
				cut--
			}
			line.Text, rest = line.Text[:cut], line.Text[cut:]
		}
		raw, err := json.Marshal(line)
		if err != nil {
			return err
		}
		if _, err := r.out.Write(append(raw, '\n')); err != nil {
			return err
		}
		// Only assistant text is complete. Diagnostics are cut to one line.
		if rest == "" || line.Kind != TextDelta {
			return nil
		}
		line.Text = rest
	}
}

// Fail reports the classified cause as the last line of the turn.
func (r *Reporter) Fail(err error) error {
	code := CodeOf(err)
	if code == "" {
		code = ExecutionFailed
	}
	return r.Send(Line{Kind: Failed, Code: code, Text: err.Error()})
}
