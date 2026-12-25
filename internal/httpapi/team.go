package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"gorm.io/gorm"
)

// NewTeam authenticates opaque bearer credentials against persisted token digests.
func NewTeam(db *gorm.DB) http.Handler {
	teams := postgres.Team{DB: db}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == r.Header.Get("Authorization") || len(token) < 32 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		user, err := teams.Authenticate(r.Context(), token)
		if err != nil {
			slog.Warn("team authentication rejected")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if r.Method == http.MethodDelete && r.URL.Path == "/v1/me/token" {
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
			if teams.RevokeToken(ctx, user, digest) != nil {
				writeJSON(w, 503, map[string]string{"error": "revocation unavailable"})
				return
			}
			writeJSON(w, 200, map[string]string{"status": "revoked"})
			return
		}
		if r.Method == http.MethodPut && r.URL.Path == "/v1/me/preferences" {
			var prefs json.RawMessage
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			if dec.Decode(&prefs) != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
				writeJSON(w, 400, map[string]string{"error": "invalid preferences"})
				return
			}
			if teams.Preferences(ctx, user, prefs) != nil {
				writeJSON(w, 503, map[string]string{"error": "preferences unavailable"})
				return
			}
			writeJSON(w, 200, map[string]string{"status": "updated"})
			return
		}
		project := ""
		if len(parts) == 4 && parts[0] == "v1" && parts[1] == "organizations" && parts[3] == "settings" && r.Method == http.MethodPut {
			if !uuidPattern.MatchString(parts[2]) {
				writeJSON(w, 400, map[string]string{"error": "invalid organization ID"})
				return
			}
			var input struct {
				Expected int64           `json:"expected_revision"`
				Config   json.RawMessage `json:"config"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
			dec.DisallowUnknownFields()
			if dec.Decode(&input) != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
				writeJSON(w, 400, map[string]string{"error": "invalid settings"})
				return
			}
			policy, err := teams.SetSystemPolicy(ctx, parts[2], user, input.Expected, input.Config)
			if err != nil {
				writeJSON(w, 409, map[string]string{"error": "settings update rejected"})
				return
			}
			writeJSON(w, 200, policy)
			return
		}
		if len(parts) >= 3 && parts[0] == "v1" {
			switch parts[1] {
			case "projects":
				project = parts[2]
			case "tasks", "runs":
				if !uuidPattern.MatchString(parts[2]) {
					writeJSON(w, 400, map[string]string{"error": "invalid ID"})
					return
				}
				table := "tasks"
				if parts[1] == "runs" {
					table = "runs"
				}
				var found struct{ ProjectID string }
				if err := db.WithContext(r.Context()).Table(table).Select("project_id").
					Where("id=?", parts[2]).Take(&found).Error; err == nil {
					project = found.ProjectID
				}
			}
		}
		if !uuidPattern.MatchString(project) {
			writeJSON(w, 404, map[string]string{"error": "not found"})
			return
		}
		_, err = teams.Authorize(r.Context(), project, user, r.Method != http.MethodGet)
		if err != nil {
			slog.Warn("project access rejected", "user_id", user, "project_id", project, "method", r.Method)
			writeJSON(w, 404, map[string]string{"error": "not found"})
			return
		}
		if parts[1] == "projects" && teamAdmin(w, r, teams, project, user, parts) {
			return
		}
		handler, err := NewIntake(postgres.Tasks{DB: db, ProjectReads: r.Method == http.MethodGet, TeamAccess: true}, project, user, token)
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "unavailable"})
			return
		}
		handler.ServeHTTP(w, r)
	})
}
