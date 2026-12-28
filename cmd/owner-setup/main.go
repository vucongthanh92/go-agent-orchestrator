// Command owner-setup authorizes first-owner enrollment on the local machine.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func main() {
	existing := flag.String("existing-user", "", "explicit existing user UUID to link (required if users already exist)")
	flag.Parse()
	if os.Getenv("DATABASE_URL") == "" || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "explicit DATABASE_URL and named flags required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, closeDB, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "database unavailable")
		os.Exit(1)
	}
	defer closeDB()
	code, err := (postgres.GitHubOwner{DB: db}).IssueSetup(ctx, *existing)
	if err != nil {
		fmt.Fprintln(os.Stderr, "setup rejected: installation must be unclaimed; select --existing-user explicitly when users exist")
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"setup_code": code, "expires_in": "10 minutes"})
}
