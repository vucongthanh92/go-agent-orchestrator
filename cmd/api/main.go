// Command api serves the local PostgreSQL task intake API.
package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/httpapi"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/sourcesync"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/webui"
	webassets "github.com/vucongthanh92/go-agent-orchestrator/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	address, err := listenAddress(os.Getenv("API_LISTEN_ADDRESS"), os.Getenv("API_AUTH_MODE"))
	if err != nil {
		return err
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		return errors.New("invalid PostgreSQL configuration")
	}
	defer closeDB()
	var handler http.Handler
	switch os.Getenv("API_AUTH_MODE") {
	case "team":
		handler = httpapi.NewTeam(db)
	case "development":
		handler, err = httpapi.NewIntake(postgres.Tasks{DB: db},
			os.Getenv("API_PROJECT_ID"), os.Getenv("API_OWNER_ID"), os.Getenv("API_TOKEN"))
		if err != nil {
			return err
		}
	default:
		return errors.New("API_AUTH_MODE must be team or development")
	}
	if os.Getenv("LOCAL_GITHUB_LOGIN") == "true" && os.Getenv("LOCAL_UI_ORIGIN") == "" {
		return errors.New("LOCAL_UI_ORIGIN is required for GitHub browser login")
	}
	if origin := os.Getenv("LOCAL_UI_ORIGIN"); origin != "" {
		if os.Getenv("API_AUTH_MODE") != "team" {
			return errors.New("local browser Inbox requires team identity adapter")
		}
		config := httpapi.LocalUIConfig{Origin: origin, IngressBaseURL: os.Getenv("LOCAL_WEBHOOK_URL")}
		var local http.Handler
		var localErr error
		if os.Getenv("LOCAL_GITHUB_LOGIN") == "true" {
			clientID, secret := os.Getenv("GAO_GITHUB_CLIENT_ID"), os.Getenv("GAO_GITHUB_CLIENT_SECRET")
			if clientID == "" || secret == "" {
				return errors.New("dedicated GAO_GITHUB_CLIENT_ID and GAO_GITHUB_CLIENT_SECRET required")
			}
			vault, vaultErr := auth.LoadVault(os.Getenv("GAO_CREDENTIAL_KEY_FILE"))
			if vaultErr != nil {
				return vaultErr
			}
			callback := "http://127.0.0.1:8080/v1/ui/auth/github/callback"
			login := gh.OAuth{ClientID: clientID, ClientSecret: secret, Callback: callback}
			githubUI := httpapi.GitHubUIConfig{Local: config, Callback: callback, Vault: vault, Login: login, SourceSync: true}
			var reader *gh.RepositoryReader
			if appID, keyFile := os.Getenv("GAO_GITHUB_READ_APP_CLIENT_ID"), os.Getenv("GAO_GITHUB_READ_APP_KEY_FILE"); appID != "" || keyFile != "" {
				key, keyErr := loadGitHubAppKey(keyFile)
				if keyErr != nil {
					return keyErr
				}
				reader, err = gh.NewRepositoryReader(appID, key, nil)
				if err != nil {
					return err
				}
				githubUI.RepositoryRead = reader
			}
			if appID, keyFile := os.Getenv("GAO_GITHUB_PUBLISH_APP_CLIENT_ID"), os.Getenv("GAO_GITHUB_PUBLISH_APP_KEY_FILE"); appID != "" || keyFile != "" {
				key, keyErr := loadGitHubAppKey(keyFile)
				if keyErr != nil {
					return keyErr
				}
				verifier, verifierErr := gh.NewRepositoryPublishVerifier(appID, key, reader, nil)
				if verifierErr != nil {
					return verifierErr
				}
				githubUI.PublishGrants = verifier
			}
			var jiraConnections *jira.Connections
			if credentialFile := os.Getenv("GAO_JIRA_CONNECTIONS_FILE"); credentialFile != "" {
				data, fileErr := loadPrivateConfig(credentialFile, 64<<10)
				if fileErr != nil {
					return errors.New("Jira credentials require a private connections file")
				}
				connections, connectionErr := jira.NewConnections(bytes.NewReader(data), nil)
				if connectionErr != nil {
					return connectionErr
				}
				jiraConnections = connections
				githubUI.JiraConnections = connections
			}
			local, localErr = httpapi.NewGitHubUI(db, githubUI)
			if localErr == nil {
				syncCtx, stopSync := context.WithCancel(ctx)
				syncDone := make(chan struct{})
				defer func() { stopSync(); <-syncDone }()
				service := sourcesync.Service{Store: postgres.GitHubOwner{DB: db, Vault: vault}, GitHub: login, ReadApp: reader, Jira: jiraConnections}
				go func() {
					defer close(syncDone)
					service.Run(syncCtx)
				}()
			}
		} else {
			local, localErr = httpapi.NewLocalUI(db, config)
		}
		if localErr != nil {
			return localErr
		}
		regular := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/ui/") {
				local.ServeHTTP(w, r)
				return
			}
			regular.ServeHTTP(w, r)
		})
	} else {
		regular := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/ui/") {
				http.NotFound(w, r)
				return
			}
			regular.ServeHTTP(w, r)
		})
	}
	if os.Getenv("GITHUB_WEBHOOK_SECRET") != "" {
		regular := handler
		webhook := httpapi.NewWebhook(postgres.Tasks{DB: db}, httpapi.WebhookConfig{
			Project: os.Getenv("GITHUB_PROJECT_ID"), Owner: os.Getenv("GITHUB_OWNER_ID"),
			Repository: os.Getenv("GITHUB_REPOSITORY"), Actor: os.Getenv("GITHUB_ALLOWED_ACTOR"),
			BaseSHA: os.Getenv("GITHUB_BASE_SHA"), Secret: []byte(os.Getenv("GITHUB_WEBHOOK_SECRET")),
		})
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/integrations/github/webhook" {
				webhook.ServeHTTP(w, r)
				return
			}
			regular.ServeHTTP(w, r)
		})
	}
	wrapped := handler
	handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			w.WriteHeader(http.StatusOK)
			return
		case "/readyz":
			check, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			var one int
			if err := db.WithContext(check).Raw("SELECT 1").Row().Scan(&one); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		default:
			wrapped.ServeHTTP(w, r)
		}
	})
	if assets, assetErr := webassets.Files(); assetErr == nil {
		handler, err = webui.New(handler, assets)
		if err != nil {
			return err
		}
	} else if !errors.Is(assetErr, webassets.ErrNotBuilt) {
		return assetErr
	}
	server := &http.Server{
		Addr: address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second,
	}
	shutdown := make(chan struct{})
	shutdownDone := make(chan error, 1)
	defer close(shutdown)
	go func() {
		select {
		case <-ctx.Done():
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(deadline); err != nil {
				_ = server.Close()
				shutdownDone <- err
				return
			}
			shutdownDone <- nil
		case <-shutdown:
		}
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-shutdownDone
}

func loadGitHubAppKey(path string) ([]byte, error) {
	key, err := loadPrivateConfig(path, 32<<10)
	if err != nil {
		return nil, errors.New("GitHub App key requires a readable private regular PEM file")
	}
	return key, nil
}

func loadPrivateConfig(path string, maxSize int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxSize {
		return nil, errors.New("configuration requires a private regular file")
	}
	return os.ReadFile(path)
}
