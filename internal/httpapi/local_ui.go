package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

const uiCookie = "gao_local_inbox"

type LocalUIConfig struct {
	Origin, IngressBaseURL string
	Owner                  *postgres.GitHubOwner
}

func localHTTP(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "http" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && loopbackHost(u.Host)
}
func loopbackHost(host string) bool {
	u, err := url.Parse("http://" + host)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	h := u.Hostname()
	ip := net.ParseIP(h)
	return h == "localhost" || (ip != nil && ip.IsLoopback())
}
func sessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: uiCookie, Value: token, Path: "/v1/ui", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}
func cookieToken(r *http.Request) string {
	token := ""
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == uiCookie {
			token = c.Value
			count++
		}
	}
	if count != 1 {
		return ""
	}
	return token
}

// NewLocalUI is an opt-in loopback-only browser boundary, not social login.
// Its cookie is never accepted by team API, owner approvals or publication.
func NewLocalUI(db *gorm.DB, config LocalUIConfig) (http.Handler, error) {
	if config.IngressBaseURL == "" {
		config.IngressBaseURL = "http://127.0.0.1:8082"
	}
	if db == nil || !localHTTP(config.Origin) || !localHTTP(config.IngressBaseURL) {
		return nil, errors.New("local UI requires explicit HTTP loopback origins")
	}
	store := postgres.LocalUI{DB: db}
	mux := http.NewServeMux()
	busy := make(chan struct{}, 4)
	mux.HandleFunc("POST /v1/ui/session", func(w http.ResponseWriter, r *http.Request) {
		if config.Owner != nil && hasCookie(r, ownerCookie) {
			writeJSON(w, 409, map[string]string{"error": "sign out of owner session before pairing"})
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			writeJSON(w, 429, map[string]string{"error": "pairing busy"})
			return
		}
		var input struct {
			Code string `json:"code"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
			writeJSON(w, 400, map[string]string{"error": "pairing code required"})
			return
		}
		session, err := store.Pair(r.Context(), input.Code)
		if err != nil {
			if errors.Is(err, postgres.ErrForbidden) {
				writeJSON(w, 401, map[string]string{"error": "invalid, expired or used code"})
			} else {
				writeJSON(w, 503, map[string]string{"error": "pairing unavailable"})
			}
			return
		}
		sessionCookie(w, session.Token, 3600)
		writeJSON(w, 200, session)
	})
	protected := func(next func(http.ResponseWriter, *http.Request, postgres.UISession)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var session postgres.UISession
			var err error
			if config.Owner != nil && hasCookie(r, ownerCookie) {
				session, err = config.Owner.InboxSession(r.Context(), namedCookie(r, ownerCookie))
			} else {
				session, err = store.Session(r.Context(), cookieToken(r))
			}
			if err != nil {
				if errors.Is(err, postgres.ErrOnboarding) {
					writeJSON(w, 409, map[string]string{"error": "onboarding_required"})
					return
				}
				if errors.Is(err, postgres.ErrForbidden) {
					sessionCookie(w, "", -1)
					if config.Owner != nil && hasCookie(r, ownerCookie) {
						ownerSessionCookie(w, "", -1)
					}
					writeJSON(w, 401, map[string]string{"error": "local session required"})
				} else {
					writeJSON(w, 503, map[string]string{"error": "session unavailable"})
				}
				return
			}
			if r.Method != http.MethodGet && (len(r.Header.Values("X-CSRF-Token")) != 1 || subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1) {
				writeJSON(w, 403, map[string]string{"error": "CSRF check failed"})
				return
			}
			next(w, r, session)
		}
	}
	mux.HandleFunc("GET /v1/ui/session", protected(func(w http.ResponseWriter, r *http.Request, s postgres.UISession) { writeJSON(w, 200, s) }))
	mux.HandleFunc("POST /v1/ui/logout", protected(func(w http.ResponseWriter, r *http.Request, s postgres.UISession) {
		var err error
		if config.Owner != nil && hasCookie(r, ownerCookie) {
			err = config.Owner.Logout(r.Context(), namedCookie(r, ownerCookie))
		} else {
			err = store.Logout(r.Context(), cookieToken(r))
		}
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "disconnect unavailable"})
			return
		}
		sessionCookie(w, "", -1)
		if config.Owner != nil && hasCookie(r, ownerCookie) {
			ownerSessionCookie(w, "", -1)
		}
		writeJSON(w, 200, map[string]string{"status": "disconnected"})
	}))
	mux.HandleFunc("GET /v1/ui/sources", protected(func(w http.ResponseWriter, r *http.Request, s postgres.UISession) {
		sources, err := store.Sources(r.Context(), s.ProjectID)
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "sources unavailable"})
			return
		}
		for i := range sources {
			sources[i].ReceiverURL = config.IngressBaseURL + "/webhooks/" + sources[i].Provider + "/" + sources[i].ID
		}
		writeJSON(w, 200, map[string]any{"sources": sources})
	}))
	mux.HandleFunc("GET /v1/ui/inbox", protected(func(w http.ResponseWriter, r *http.Request, s postgres.UISession) {
		before := r.URL.Query().Get("before")
		if before != "" && !uuidPattern.MatchString(before) {
			writeJSON(w, 400, map[string]string{"error": "invalid cursor"})
			return
		}
		items, err := (postgres.Tasks{DB: db, TeamAccess: true}).Inbox(r.Context(), s.ProjectID, s.UserID, before)
		if err != nil {
			writeJSON(w, 503, map[string]string{"error": "Inbox unavailable"})
			return
		}
		next := ""
		if len(items) == 50 {
			next = items[len(items)-1].ID
		}
		writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
	}))
	mux.HandleFunc("POST /v1/ui/inbox/{item_id}/tasks", protected(func(w http.ResponseWriter, r *http.Request, s postgres.UISession) {
		var input struct {
			Revision string `json:"accepted_revision"`
			Base     string `json:"base_sha"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		keys := r.Header.Values("Idempotency-Key")
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !uuidPattern.MatchString(r.PathValue("item_id")) || len(input.Revision) != 64 || !shaPattern.MatchString(input.Revision) || !shaPattern.MatchString(input.Base) || len(keys) != 1 || len(keys[0]) > 128 || strings.TrimSpace(keys[0]) == "" {
			writeJSON(w, 400, map[string]string{"error": "accepted revision, immutable base and request key required"})
			return
		}
		receipt, err := (postgres.Tasks{DB: db, TeamAccess: true}).CreateInboxTask(r.Context(), s.ProjectID, s.UserID, r.PathValue("item_id"), input.Revision, keys[0], task.Intake{BaseSHA: strings.ToLower(input.Base)})
		switch {
		case err == nil:
			writeJSON(w, 202, receipt)
		case errors.Is(err, inbox.ErrConflict), errors.Is(err, task.ErrKeyConflict):
			writeJSON(w, 409, map[string]string{"error": "source or request changed; refresh Inbox"})
		case errors.Is(err, postgres.ErrForbidden):
			writeJSON(w, 404, map[string]string{"error": "item unavailable"})
		default:
			writeJSON(w, 503, map[string]string{"error": "task intake unavailable; refresh before retry"})
		}
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		origin := r.Header.Get("Origin")
		if !loopbackHost(r.Host) || len(r.Header.Values("Origin")) > 1 || (origin != "" && origin != config.Origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Method != http.MethodGet && origin != config.Origin) {
			writeJSON(w, 403, map[string]string{"error": "local origin required"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}
