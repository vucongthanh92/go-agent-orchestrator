package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

func incomingSource(provider string) inbox.Source {
	origin := "https://github.com"
	secret := strings.Repeat("synthetic-github-", 3)
	if provider == "jira" {
		origin = "https://fixture.atlassian.net"
		secret = strings.Repeat("synthetic-jira-", 3)
	}
	return inbox.Source{ID: "00000000-0000-0000-0000-000000000044", ProjectID: "00000000-0000-0000-0000-000000000003", OwnerID: "00000000-0000-0000-0000-000000000002", Provider: provider, ContainerID: "123", Origin: origin, Secret: []byte(secret)}
}

func signIncoming(raw []byte, secret []byte) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(raw)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func githubIncoming(title, updated string) []byte {
	return []byte(`{"action":"opened","repository":{"id":123,"full_name":"fixture/repo"},"issue":{"id":456,"number":7,"title":"` + title + `","body":"Synthetic request","state":"open","updated_at":"` + updated + `"}}`)
}

func jiraIncoming() []byte {
	return []byte(`{"webhookEvent":"jira:issue_created","issue":{"id":"456","key":"FIX-7","fields":{"project":{"id":"123"},"summary":"Synthetic Jira request","description":{"type":"doc","content":[]},"status":{"name":"To Do"},"updated":"2026-12-28T12:00:00.000+0000"}}}`)
}

type incomingFake struct {
	calls  int
	change *inbox.Change
	err    error
}

func (s *incomingFake) Receive(_ context.Context, _, _, _ string, c *inbox.Change) error {
	s.calls++
	s.change = c
	return s.err
}

func TestSignedIncomingBoundary(t *testing.T) {
	for _, provider := range []string{"github", "jira"} {
		t.Run(provider, func(t *testing.T) {
			source := incomingSource(provider)
			raw := githubIncoming("Synthetic request", "2026-12-28T12:00:00Z")
			if provider == "jira" {
				raw = jiraIncoming()
			}
			for _, scenario := range []string{"valid", "bad-signature", "wrong-source", "missing-delivery", "duplicate-signature", "private-route", "db-failure", "delivery-conflict", "oversize"} {
				t.Run(scenario, func(t *testing.T) {
					store := &incomingFake{}
					handler, err := NewIngress(store, []inbox.Source{source})
					if err != nil {
						t.Fatal(err)
					}
					payload := raw
					if scenario == "wrong-source" {
						payload = bytes.ReplaceAll(raw, []byte("123"), []byte("999"))
					}
					if scenario == "oversize" {
						payload = bytes.Repeat([]byte("x"), (1<<20)+1)
					}
					r := httptest.NewRequest("POST", "/webhooks/"+provider+"/"+source.ID, bytes.NewReader(payload))
					signature, delivery := "X-Hub-Signature-256", "X-GitHub-Delivery"
					if provider == "jira" {
						signature, delivery = "X-Hub-Signature", "X-Atlassian-Webhook-Identifier"
					}
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set(signature, signIncoming(payload, source.Secret))
					r.Header.Set(delivery, "delivery-1")
					r.Header.Set("X-GitHub-Event", "issues")
					expected, calls := 202, 1
					switch scenario {
					case "bad-signature":
						r.Header.Set(signature, "sha256="+strings.Repeat("0", 64))
						expected, calls = 401, 0
					case "wrong-source":
						expected, calls = 400, 0
					case "missing-delivery":
						r.Header.Del(delivery)
						expected, calls = 400, 0
					case "duplicate-signature":
						r.Header.Add(signature, r.Header.Get(signature))
						expected, calls = 401, 0
					case "private-route":
						r.URL.Path = "/v1/projects/" + source.ProjectID + "/inbox"
						expected, calls = 404, 0
					case "db-failure":
						store.err = errors.New("synthetic failure")
						expected = 503
					case "delivery-conflict":
						store.err = inbox.ErrConflict
						expected = 409
					case "oversize":
						expected, calls = 413, 0
					}
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					if w.Code != expected || store.calls != calls {
						t.Fatalf("status %d calls %d: %s", w.Code, store.calls, w.Body)
					}
					if scenario == "valid" && (store.change == nil || store.change.ExternalID != "456") {
						t.Fatal("missing normalized work")
					}
				})
			}
		})
	}
}

func TestIngressRequiresIndependentSecrets(t *testing.T) {
	first := incomingSource("github")
	second := incomingSource("jira")
	second.ID = "00000000-0000-0000-0000-000000000045"
	second.Secret = first.Secret
	if _, err := NewIngress(&incomingFake{}, []inbox.Source{first, second}); err == nil {
		t.Fatal("reused cross-source secret accepted")
	}
}

func TestIngressPingAndPayloadExclusion(t *testing.T) {
	source := incomingSource("github")
	for _, tc := range []struct {
		event, body string
		status      int
		calls       int
	}{
		{"ping", `{"repository":{"id":123,"full_name":"fixture/repo"}}`, 202, 1},
		{"issues", `{"action":"opened","repository":{"id":123,"full_name":"fixture/repo"},"issue":{"id":456,"number":7,"title":"PR","state":"open","updated_at":"2026-12-28T12:00:00Z","pull_request":{}}}`, 400, 0},
	} {
		store := &incomingFake{}
		h, err := NewIngress(store, []inbox.Source{source})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/webhooks/github/"+source.ID, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Hub-Signature-256", signIncoming([]byte(tc.body), source.Secret))
		r.Header.Set("X-GitHub-Delivery", "ping-1")
		r.Header.Set("X-GitHub-Event", tc.event)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || store.calls != tc.calls || store.change != nil {
			t.Fatalf("event %s: %d %+v", tc.event, w.Code, store)
		}
	}
}
