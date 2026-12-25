package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func teamAdmin(w http.ResponseWriter, r *http.Request, teams postgres.Team, project, user string, parts []string) bool {
	if r.Method == http.MethodDelete && len(parts) == 5 && parts[3] == "members" {
		if !uuidPattern.MatchString(parts[4]) {
			writeJSON(w, 400, map[string]string{"error": "invalid user ID"})
			return true
		}
		if err := teams.RevokeMember(r.Context(), project, user, parts[4]); err != nil {
			writeJSON(w, 403, map[string]string{"error": "membership update rejected"})
		} else {
			writeJSON(w, 200, map[string]string{"status": "revoked"})
		}
		return true
	}
	if r.Method == http.MethodGet && len(parts) == 4 && parts[3] == "usage" {
		usage, err := teams.Usage(r.Context(), project, user)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": "usage unavailable"})
		} else {
			writeJSON(w, 200, usage)
		}
		return true
	}
	if r.Method != http.MethodPut || len(parts) < 4 {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	var err error
	switch {
	case len(parts) == 5 && parts[3] == "members":
		if !uuidPattern.MatchString(parts[4]) {
			writeJSON(w, 400, map[string]string{"error": "invalid user ID"})
			return true
		}
		var input struct {
			Role  string `json:"role"`
			Limit int64  `json:"limit_units"`
		}
		err = dec.Decode(&input)
		if err == nil && dec.Decode(new(json.RawMessage)) == io.EOF {
			err = teams.SetMember(r.Context(), project, user, parts[4], input.Role, input.Limit)
		} else {
			writeJSON(w, 400, map[string]string{"error": "invalid member input"})
			return true
		}
	case len(parts) == 4 && parts[3] == "settings":
		var input struct {
			Expected int64           `json:"expected_revision"`
			Config   json.RawMessage `json:"config"`
		}
		err = dec.Decode(&input)
		if err != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
			writeJSON(w, 400, map[string]string{"error": "invalid settings"})
			return true
		}
		var policy postgres.Policy
		policy, err = teams.SetPolicy(r.Context(), project, user, input.Expected, input.Config)
		if err == nil {
			writeJSON(w, 200, policy)
			return true
		}
	default:
		return false
	}
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]string{"status": "updated"})
	case errors.Is(err, postgres.ErrForbidden):
		writeJSON(w, 403, map[string]string{"error": "forbidden"})
	case errors.Is(err, postgres.ErrQuota):
		writeJSON(w, 409, map[string]string{"error": "conflicting update"})
	default:
		writeJSON(w, 503, map[string]string{"error": "update unavailable"})
	}
	return true
}
