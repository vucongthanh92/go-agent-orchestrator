// Command team-member issues a centrally managed local team credential.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func main() {
	project := flag.String("project", "", "project UUID")
	actor := flag.String("actor", "", "organization admin and project lead UUID")
	subject := flag.String("subject", "", "verified external identity subject")
	role := flag.String("role", "developer", "developer, viewer or project_lead")
	quota := flag.Int64("quota", 3, "dispatch-unit limit")
	flag.Parse()
	if *project == "" || *actor == "" || *subject == "" || os.Getenv("DATABASE_URL") == "" {
		fmt.Fprintln(os.Stderr, "project, actor, subject and DATABASE_URL required")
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
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		fmt.Fprintln(os.Stderr, "token generation failed")
		os.Exit(1)
	}
	token := hex.EncodeToString(random)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	user, err := (postgres.Team{DB: db}).Enroll(ctx, *project, *actor, *subject, *role, *quota, digest)
	if err != nil {
		fmt.Fprintln(os.Stderr, "enrollment rejected; transaction rolled back")
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"project_id": *project, "user_id": user, "token": token})
}
