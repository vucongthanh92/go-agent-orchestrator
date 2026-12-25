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
	"gorm.io/gorm"
)

// This trusted local administration command creates a new synthetic team.
// It prints its new token once, while storing only the token digest.
func main() {
	subject := flag.String("subject", "", "external identity subject for the initial lead")
	repo := flag.String("repo", "", "repository in owner/name form")
	limit := flag.Int64("quota", 30, "dispatch-unit quota for the initial lead")
	flag.Parse()
	if *subject == "" || *repo == "" || *limit < 1 || os.Getenv("DATABASE_URL") == "" {
		fmt.Fprintln(os.Stderr, "subject, repo, positive quota and DATABASE_URL are required")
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
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		fmt.Fprintln(os.Stderr, "token generation failed")
		os.Exit(1)
	}
	token := hex.EncodeToString(tokenBytes)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	var org, user, project string
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw("INSERT INTO organizations(id,name) VALUES(gen_random_uuid(),'Local team') RETURNING id::text").Row().Scan(&org); err != nil {
			return err
		}
		if err := tx.Raw("INSERT INTO users(id,external_subject,display_name) VALUES(gen_random_uuid(),?,?) RETURNING id::text", *subject, *subject).Row().Scan(&user); err != nil {
			return err
		}
		if err := tx.Raw("INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES(gen_random_uuid(),?::text::uuid,'github',?,?,'main') RETURNING id::text", org, *repo, "https://github.com/"+*repo).Row().Scan(&project); err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO organization_members VALUES(?::text::uuid,?::text::uuid,'admin')", org, user).Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO project_members VALUES(?::text::uuid,?::text::uuid,'project_lead')", project, user).Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES(?::text::uuid,?::text::uuid,?)", project, user, *limit).Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO policy_versions(id,project_id,revision,config_json,digest,created_by) VALUES(gen_random_uuid(),?::text::uuid,1,'{}',?,?::text::uuid)", project, fmt.Sprintf("%x", sha256.Sum256([]byte("{}"))), user).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO api_tokens(digest,user_id,expires_at) VALUES(?,?::text::uuid,clock_timestamp()+interval '24 hours')", digest, user).Error
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "team bootstrap failed; transaction rolled back")
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"organization_id": org, "project_id": project, "user_id": user, "token": token})
}
