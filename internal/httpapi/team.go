package httpapi

import (
	"net/http"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"gorm.io/gorm"
)

// NewTeam authenticates opaque bearer credentials against persisted token digests.
func NewTeam(db *gorm.DB) http.Handler {
	teams := postgres.Team{DB: db}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == r.Header.Get("Authorization") || len(token) < 32 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		user, err := teams.Authenticate(r.Context(), token)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		project := ""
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
			writeJSON(w, 404, map[string]string{"error": "not found"})
			return
		}
		handler, err := NewIntake(postgres.Tasks{DB: db}, project, user, token)
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "unavailable"})
			return
		}
		handler.ServeHTTP(w, r)
	})
}
