// Command ui-pair issues a one-time project-scoped code for the local Inbox UI.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"os"
	"time"
)

func main() {
	project := flag.String("project", "", "existing project UUID")
	user := flag.String("user", "", "existing project-lead user UUID")
	flag.Parse()
	if *project == "" || *user == "" || os.Getenv("DATABASE_URL") == "" {
		fmt.Fprintln(os.Stderr, "project, user and DATABASE_URL required")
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
	pair, err := (postgres.LocalUI{DB: db}).IssuePairCode(ctx, *project, *user)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pairing rejected; existing enabled project and lead required")
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(pair)
}
