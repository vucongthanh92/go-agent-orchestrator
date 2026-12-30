package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

var ErrConnection = errors.New("Jira Cloud connection unavailable")
var cloudIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func ValidCloudID(id string) bool {
	return cloudIDPattern.MatchString(id)
}

type cloudCredential struct {
	CloudID string `json:"cloud_id"`
	Email   string `json:"email"`
	Token   string `json:"token"`
}

// Connections only sends credentials to the fixed Atlassian Cloud gateway.
type Connections struct {
	sites  map[string]cloudCredential
	client *http.Client
}

func NewConnections(data io.Reader, transport http.RoundTripper) (*Connections, error) {
	decoder := json.NewDecoder(io.LimitReader(data, 64<<10))
	decoder.DisallowUnknownFields()
	var credentials []cloudCredential
	if decoder.Decode(&credentials) != nil || len(credentials) == 0 || decoder.Decode(new(any)) != io.EOF {
		return nil, ErrConnection
	}
	sites := make(map[string]cloudCredential, len(credentials))
	for _, credential := range credentials {
		id := strings.ToLower(credential.CloudID)
		if !ValidCloudID(id) || sites[id].Token != "" ||
			!strings.Contains(credential.Email, "@") || strings.ContainsAny(credential.Email, ":\r\n ") ||
			credential.Token == "" || strings.ContainsAny(credential.Token, "\r\n ") {
			return nil, ErrConnection
		}
		sites[id] = credential
	}
	return &Connections{sites: sites, client: &http.Client{
		Transport: transport, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Connections) VerifyProject(ctx context.Context, cloudID string, projectID int64) error {
	credential, ok := c.sites[cloudID]
	if !ok || projectID <= 0 {
		return ErrConnection
	}
	root := "https://api.atlassian.com/ex/jira/" + cloudID + "/rest/api/3"
	id := strconv.FormatInt(projectID, 10)
	var project struct {
		ID       string `json:"id"`
		Archived bool   `json:"archived"`
	}
	if err := c.get(ctx, root+"/project/"+id, credential, &project); err != nil || project.ID != id || project.Archived {
		return ErrConnection
	}
	query := url.Values{"jql": {"project = " + id}, "maxResults": {"1"}, "fields": {"project"}}
	var search struct {
		Issues []struct {
			Fields struct {
				Project struct {
					ID string `json:"id"`
				} `json:"project"`
			} `json:"fields"`
		} `json:"issues"`
	}
	if err := c.get(ctx, root+"/search/jql?"+query.Encode(), credential, &search); err != nil || search.Issues == nil || len(search.Issues) > 1 {
		return ErrConnection
	}
	if len(search.Issues) == 1 && search.Issues[0].Fields.Project.ID != id {
		return ErrConnection
	}
	return nil
}

func (c *Connections) get(ctx context.Context, endpoint string, credential cloudCredential, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ErrConnection
	}
	req.SetBasicAuth(credential.Email, credential.Token)
	req.Header.Set("Accept", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return ErrConnection
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || res.Header.Get("Retry-After") != "" && res.StatusCode >= 400 {
		return inbox.ProviderRetry(res.Header, time.Now())
	}
	if res.StatusCode == http.StatusBadRequest && req.URL.Query().Has("nextPageToken") {
		return &inbox.SyncError{ResetCursor: true}
	}
	if res.StatusCode != http.StatusOK {
		return ErrConnection
	}
	const maxBody = 1 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(data) > maxBody || json.Unmarshal(data, out) != nil {
		return fmt.Errorf("%w: invalid response", ErrConnection)
	}
	return nil
}
