// Package inbox contains provider-neutral incoming work, never execution grants.
package inbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var ErrConflict = errors.New("incoming work revision or delivery conflict")
var ErrUnsupported = errors.New("unsupported incoming event")
var ErrPayload = errors.New("invalid incoming event")

var uuid = regexp.MustCompile(`^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)
var digits = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
var delivery = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

type Source struct {
	ID          string `json:"id"`
	ProjectID   string `json:"project_id"`
	OwnerID     string `json:"owner_id"`
	Provider    string `json:"provider"`
	Origin      string `json:"origin"`
	ContainerID string `json:"container_id"`
	Enabled     bool   `json:"-"`
	Secret      []byte `json:"-" gorm:"-"`
}

func (s Source) Validate() error {
	if !uuid.MatchString(s.ID) || !uuid.MatchString(s.ProjectID) || !uuid.MatchString(s.OwnerID) || !digits.MatchString(s.ContainerID) {
		return ErrPayload
	}
	if !ValidSourceOrigin(s.Provider, s.Origin) {
		return ErrPayload
	}
	return nil
}

func ValidSourceOrigin(provider, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.Port() != "" {
		return false
	}
	if provider == "github" && origin == "https://github.com" {
		return true
	}
	if provider == "jira" && strings.HasSuffix(u.Hostname(), ".atlassian.net") && u.Host == strings.ToLower(u.Host) {
		return true
	}
	return false
}

type Change struct {
	ExternalID string    `json:"external_id"`
	Key        string    `json:"key"`
	Title      string    `json:"title"`
	Body       string    `json:"body"`
	State      string    `json:"state"`
	URL        string    `json:"url"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (c Change) Validate() error {
	if !digits.MatchString(c.ExternalID) || c.Key == "" || len(c.Key) > 128 || strings.TrimSpace(c.Title) == "" || len(c.Title) > 256 || len(c.Body) > 64<<10 || c.State == "" || len(c.State) > 128 || c.UpdatedAt.IsZero() {
		return ErrPayload
	}
	return nil
}

func (c Change) Snapshot() (string, []byte) {
	raw, _ := json.Marshal(c)
	return Digest(raw), raw
}

func Digest(raw []byte) string     { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func ValidDelivery(id string) bool { return delivery.MatchString(id) }

// VerifySignature validates exact request bytes with the pinned SHA-256 contract.
func VerifySignature(raw []byte, signature string, secret []byte) bool {
	if len(secret) < 32 || !strings.HasPrefix(signature, "sha256=") {
		return false
	}
	actual, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(raw)
	return hmac.Equal(actual, mac.Sum(nil))
}

type Item struct {
	TaskID           string          `json:"task_id,omitempty" gorm:"-"`
	RunID            string          `json:"run_id,omitempty" gorm:"-"`
	TaskState        string          `json:"task_state,omitempty" gorm:"-"`
	AcceptedRevision string          `json:"accepted_revision,omitempty" gorm:"-"`
	ID               string          `json:"id"`
	SourceID         string          `json:"source_id"`
	ExternalID       string          `json:"external_id"`
	Revision         string          `json:"revision"`
	UpdatedAt        time.Time       `json:"updated_at"`
	NeedsSync        bool            `json:"needs_sync"`
	Snapshot         json.RawMessage `json:"snapshot" gorm:"-"`
}
