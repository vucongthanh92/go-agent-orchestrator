package modelchannel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

func fixtureConfig(t *testing.T, origin string) OfflineConfig {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return OfflineConfig{Root: root, Origin: origin, FixtureToken: "fixture-model-secret",
		Binding: Binding{RunID: "run-one", Role: agent.Planner, ProfileID: "codex-primary", Model: agent.Model{ProviderID: "openai", ID: "fixture-model"}},
		Limits:  Limits{Calls: 2, RequestBytes: 512, ResponseBytes: 64, Duration: 10 * time.Second}}
}

func TestOfflineModelChannelBindingAndReplay(t *testing.T) {
	var sent atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		var data map[string]string
		err := json.NewDecoder(r.Body).Decode(&data)
		if err != nil || r.URL.RequestURI() != fixturePath || r.Method != "POST" || r.Host == "" ||
			r.Header.Get("Authorization") != "Bearer fixture-model-secret" || data["run_id"] != "run-one" ||
			data["role"] != "planner" || data["profile_id"] != "codex-primary" || data["model"] != "fixture-model" ||
			data["input"] != "https://wrong.invalid/path" || data["operation_id"] == "" || len(data) != 6 {
			t.Error("unexpected bounded model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte("fixture result"))
	}))
	defer server.Close()
	cfg := fixtureConfig(t, server.URL)
	channel, err := OpenOffline(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []Binding{
		{RunID: "run-two", Role: cfg.Binding.Role, ProfileID: cfg.Binding.ProfileID, Model: cfg.Binding.Model},
		{RunID: cfg.Binding.RunID, Role: agent.Developer, ProfileID: cfg.Binding.ProfileID, Model: cfg.Binding.Model},
		{RunID: cfg.Binding.RunID, Role: cfg.Binding.Role, ProfileID: "other-profile", Model: cfg.Binding.Model},
		{RunID: cfg.Binding.RunID, Role: cfg.Binding.Role, ProfileID: cfg.Binding.ProfileID, Model: agent.Model{ProviderID: "openai", ID: "other-model"}},
	} {
		if _, err := channel.Exchange(t.Context(), changed, "prompt"); !errors.Is(err, ErrBinding) {
			t.Fatal(err)
		}
	}
	if _, err := channel.Exchange(t.Context(), cfg.Binding, strings.Repeat("x", 500)); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if _, err := channel.Exchange(t.Context(), cfg.Binding, cfg.FixtureToken); !errors.Is(err, ErrBinding) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := channel.Exchange(ctx, cfg.Binding, "prompt"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	a, err := channel.Exchange(t.Context(), cfg.Binding, "https://wrong.invalid/path")
	if err != nil {
		t.Fatal(err)
	}
	b, err := channel.Exchange(t.Context(), cfg.Binding, "https://wrong.invalid/path")
	if err != nil || string(a.Body) != "fixture result" || a.OperationID == b.OperationID {
		t.Fatal("unexpected responses", err)
	}
	if _, err := channel.Exchange(t.Context(), cfg.Binding, "prompt"); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	cfg.Binding.Model.ID = "other-model"
	if _, err := OpenOffline(cfg); !errors.Is(err, ErrReplay) {
		t.Fatal("restart reopened a previously reserved role", err)
	}
	if sent.Load() != 2 {
		t.Fatal("a rejected exchange sent a request", sent.Load())
	}
}

func TestOfflineModelChannelFailures(t *testing.T) {
	for _, scenario := range []string{"redirect", "quota", "oversized", "deadline", "cancel", "credential-echo"} {
		t.Run(scenario, func(t *testing.T) {
			var redirected atomic.Bool
			started := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					return
				}
				switch scenario {
				case "redirect":
					if r.URL.Path == "/elsewhere" {
						redirected.Store(true)
						return
					}
					http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
				case "quota":
					w.WriteHeader(http.StatusTooManyRequests)
				case "oversized":
					_, _ = w.Write([]byte(strings.Repeat("x", 65)))
				case "deadline", "cancel":
					close(started)
					w.WriteHeader(http.StatusOK)
					w.(http.Flusher).Flush()
					select {
					case <-r.Context().Done():
					case <-time.After(2 * time.Second):
						t.Error("fixture did not observe HTTP cancellation")
					}
				case "credential-echo":
					_, _ = w.Write([]byte("fixture-model-secret"))
				}
			}))
			defer server.Close()
			cfg := fixtureConfig(t, server.URL)
			if scenario == "deadline" {
				cfg.Limits.Duration = 250 * time.Millisecond
			}
			channel, err := OpenOffline(cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if scenario == "cancel" {
				go func() {
					select {
					case <-started:
						cancel()
					case <-ctx.Done():
					}
				}()
			}
			reply, err := channel.Exchange(ctx, cfg.Binding, "prompt")
			if len(reply.Body) != 0 || !errors.Is(err, ErrResponse) || redirected.Load() {
				t.Fatal("unsafe upstream response accepted", err)
			}
			if scenario != "credential-echo" && !errors.Is(err, agent.ErrStopUnconfirmed) {
				t.Fatal("missing quarantine signal", err)
			}
			if scenario == "deadline" && !errors.Is(err, context.DeadlineExceeded) || scenario == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("missing deadline or cancellation", err)
			}
			if _, err := channel.Exchange(t.Context(), cfg.Binding, "prompt"); !errors.Is(err, ErrLimit) {
				t.Fatal("failure reopened channel", err)
			}
			if _, err := OpenOffline(cfg); !errors.Is(err, ErrReplay) {
				t.Fatal("restart lost failure reservation", err)
			}
		})
	}
}

func TestOfflineModelChannelRejectsUntrustedOrigins(t *testing.T) {
	for _, origin := range []string{"https://127.0.0.1:1234", "http://localhost:1234", "http://192.0.2.1:1234", "http://127.0.0.1:1234/route", "http://user@127.0.0.1:1234", "http://127.0.0.1:1234?model=other"} {
		if _, err := OpenOffline(fixtureConfig(t, origin)); !errors.Is(err, ErrBinding) {
			t.Fatal("accepted origin", origin, err)
		}
	}
}
