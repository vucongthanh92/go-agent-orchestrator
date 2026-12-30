package inbox

import (
	"net/http"
	"strconv"
	"time"
)

type SyncCursor struct {
	After   int64
	Through int64
	Token   string
}

type SyncBatch struct {
	Origin  string
	Changes []Change
	Next    SyncCursor
	Done    bool
}

type SyncError struct {
	RetryAfter  time.Time
	ResetCursor bool
}

func (*SyncError) Error() string { return "provider sync unavailable" }

func ProviderRetry(headers http.Header, now time.Time) *SyncError {
	var retry time.Time
	if raw := headers.Get("Retry-After"); raw != "" {
		if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil && seconds >= 0 {
			retry = now.Add(time.Duration(seconds) * time.Second)
		} else if date, err := http.ParseTime(raw); err == nil {
			retry = date
		}
	}
	if headers.Get("X-RateLimit-Remaining") == "0" {
		if seconds, err := strconv.ParseInt(headers.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			if reset := time.Unix(seconds, 0); reset.After(retry) {
				retry = reset
			}
		}
	}
	return &SyncError{RetryAfter: retry}
}
