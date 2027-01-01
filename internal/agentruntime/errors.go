package agentruntime

import "errors"

type Code string

const (
	UnsupportedRuntime Code = "UNSUPPORTED_RUNTIME"
	CapabilityMismatch Code = "CAPABILITY_MISMATCH"
	ProtocolError      Code = "PROTOCOL_ERROR"
	ProviderError      Code = "PROVIDER_ERROR"
	ToolDenied         Code = "TOOL_DENIED"
	Timeout            Code = "TIMEOUT"
	Cancelled          Code = "CANCELLED"
	OutputLimit        Code = "OUTPUT_LIMIT"
	CandidateRejected  Code = "CANDIDATE_REJECTED"
	ExecutionFailed    Code = "EXECUTION_FAILED"
	StopUnconfirmed    Code = "STOP_UNCONFIRMED"
)

// Error carries a stable code and a detail written by this repository. Vendor
// text stays in events and is not copied here.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

func Fail(code Code, detail string) error { return &Error{Code: code, Detail: detail} }

// CodeOf returns the code of the first classified error, or "" for none.
func CodeOf(err error) Code {
	var classified *Error
	if errors.As(err, &classified) {
		return classified.Code
	}
	return ""
}
