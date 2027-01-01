// Package modelchannel implements the trusted, offline model transport contract.
// Workloads have no listener, transport, endpoint or provider credentials.
package modelchannel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
)

const fixturePath = "/contract/v1/generate"
const responsesPath = "/v1/responses"

var (
	ErrBinding  = errors.New("invalid or mismatched model channel binding")
	ErrLimit    = errors.New("model channel call, size or time limit reached")
	ErrReplay   = errors.New("model channel already reserved for this run role")
	ErrResponse = errors.New("model channel rejected the upstream response")
)

type Binding struct {
	RunID     string
	Role      agent.Role
	ProfileID string
	Model     agent.Model
}

type Limits struct {
	Calls                       int
	RequestBytes, ResponseBytes int
	Duration                    time.Duration
}

// OfflineConfig accepts only a literal loopback origin and a synthetic token.
type OfflineConfig struct {
	Root, Origin, FixtureToken string
	Binding                    Binding
	Limits                     Limits
}

type Channel struct {
	cfg      OfflineConfig
	key      string
	endpoint string
	route    string
	client   *http.Client
	expires  time.Time
	mu       sync.Mutex
	calls    int
	sealed   bool
}

type Reply struct {
	Body        []byte
	OperationID string
}

func validRole(role agent.Role) bool {
	switch role {
	case agent.Planner, agent.TestAuthor, agent.Reviewer, agent.PublicationAuthor, agent.Developer:
		return true
	default:
		return false
	}
}

// OpenOffline consumes a durable, one-time reservation for the run role.
// A failed or interrupted process never silently reopens the role with a new
// model or resets its request allowance. A new approved run has a new identity.
func OpenOffline(cfg OfflineConfig) (*Channel, error) {
	return openOffline(cfg, fixturePath)
}

// OpenResponsesOffline uses the Responses wire format against a fixture only.
func OpenResponsesOffline(cfg OfflineConfig) (*Channel, error) {
	if cfg.Binding.Role != agent.Developer {
		return nil, ErrBinding
	}
	return openOffline(cfg, responsesPath)
}

func openOffline(cfg OfflineConfig, route string) (*Channel, error) {
	b := cfg.Binding
	if !cli.Identifier(b.RunID) || !cli.Identifier(b.ProfileID) || !cli.Identifier(b.Model.ID) ||
		b.Model.ProviderID != "openai" || b.Model.Variant != "" || !validRole(b.Role) ||
		!strings.HasPrefix(cfg.FixtureToken, "fixture-") || !cli.Identifier(cfg.FixtureToken) || len(cfg.FixtureToken) < 16 || !filepath.IsAbs(cfg.Root) {
		return nil, ErrBinding
	}
	lim := cfg.Limits
	if lim.Calls < 1 || lim.Calls > 16 || lim.RequestBytes < 1 || lim.RequestBytes > 128<<10 ||
		lim.ResponseBytes < 1 || lim.ResponseBytes > 1<<20 || lim.Duration <= 0 || lim.Duration > 2*time.Minute {
		return nil, ErrLimit
	}
	u, err := url.Parse(cfg.Origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, ErrBinding
	}
	addr, err := netip.ParseAddrPort(u.Host)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		return nil, ErrBinding
	}
	key := sha256.Sum256([]byte(b.RunID + "\x00" + string(b.Role)))
	id := hex.EncodeToString(key[:])
	if err := reserve(cfg.Root, id); err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 16 << 10,
		DialContext: func(ctx context.Context, network, destination string) (net.Conn, error) {
			if network != "tcp" || destination != addr.String() {
				return nil, ErrBinding
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr.String())
		},
	}
	return &Channel{cfg: cfg, key: id, endpoint: cfg.Origin + route, route: route, expires: time.Now().Add(lim.Duration),
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func reserve(root, id string) error {
	// Root is provisioned by trusted composition; no repository can select it.
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return ErrBinding
	}
	dir, err := os.Open(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := os.Mkdir(filepath.Join(root, id), 0700); errors.Is(err, os.ErrExist) {
		return ErrReplay
	} else if err != nil {
		return err
	}
	return dir.Sync()
}

func (c *Channel) Binding() Binding { return c.cfg.Binding }

// Pause prevents further requests after an adapter rejects a result or loses
// stop proof. The durable reservation also blocks reopening after restart.
func (c *Channel) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sealed = true
}

// Exchange accepts prompt data only. The transport constructs the method,
// destination, headers and selected model. An ambiguous exchange seals the
// channel and is reported as unconfirmed instead of being retried.
func (c *Channel) Exchange(ctx context.Context, b Binding, input string) (Reply, error) {
	if c.route != fixturePath {
		return Reply{}, ErrBinding
	}
	return c.exchange(ctx, b, input, func(operation string) ([]byte, error) {
		return json.Marshal(struct {
			RunID     string     `json:"run_id"`
			Role      agent.Role `json:"role"`
			ProfileID string     `json:"profile_id"`
			Model     string     `json:"model"`
			Input     string     `json:"input"`
			Operation string     `json:"operation_id"`
		}{b.RunID, b.Role, b.ProfileID, b.Model.ID, input, operation})
	})
}

func (c *Channel) exchange(ctx context.Context, b Binding, input string, encode func(string) ([]byte, error)) (Reply, error) {
	if b != c.cfg.Binding {
		return Reply{}, ErrBinding
	}
	if len(input) > c.cfg.Limits.RequestBytes || strings.TrimSpace(input) == "" || strings.ContainsRune(input, 0) {
		return Reply{}, ErrLimit
	}
	if strings.Contains(input, c.cfg.FixtureToken) {
		return Reply{}, ErrBinding
	}
	if !c.mu.TryLock() {
		return Reply{}, ErrLimit
	}
	defer c.mu.Unlock()
	if c.sealed || c.calls >= c.cfg.Limits.Calls || !time.Now().Before(c.expires) {
		return Reply{}, ErrLimit
	}
	if err := ctx.Err(); err != nil {
		return Reply{}, err
	}
	ctx, cancel := context.WithDeadline(ctx, c.expires)
	defer cancel()
	c.calls++
	operation := c.key[:32] + "-" + strconv.Itoa(c.calls)
	data, err := encode(operation)
	if err != nil {
		c.calls--
		return Reply{}, ErrBinding
	}
	if len(data) > c.cfg.Limits.RequestBytes {
		c.calls--
		return Reply{}, ErrLimit
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(data))
	if err != nil {
		return Reply{}, ErrBinding
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.FixtureToken)
	resp, err := c.client.Do(req)
	if err != nil {
		c.sealed = true
		return Reply{}, errors.Join(agent.ErrStopUnconfirmed, ctx.Err(), ErrResponse)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.sealed = true
		// The fixture contract has no terminal model evidence in an error reply.
		return Reply{}, errors.Join(agent.ErrStopUnconfirmed, ErrResponse)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(c.cfg.Limits.ResponseBytes)+1))
	if err != nil || ctx.Err() != nil || len(body) > c.cfg.Limits.ResponseBytes {
		c.sealed = true
		return Reply{}, errors.Join(agent.ErrStopUnconfirmed, ctx.Err(), ErrResponse)
	}
	if len(body) == 0 || bytes.Contains(body, []byte(c.cfg.FixtureToken)) {
		c.sealed = true
		if c.route == responsesPath {
			return Reply{}, errors.Join(agent.ErrStopUnconfirmed, ErrResponse)
		}
		return Reply{}, ErrResponse
	}
	return Reply{Body: body, OperationID: operation}, nil
}
