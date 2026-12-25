package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/vucongthanh92/go-agent-orchestrator/migrations"
	"gorm.io/gorm"
)

const ApplicationSchema = "agent_orchestrator"

// Migrate applies the embedded versions once. All DDL and ledger writes commit
// together under a transaction-level lock shared by concurrent migrators.
// schema overrides are restricted to disposable integration-test namespaces.
func Migrate(ctx context.Context, db *gorm.DB, schema string) ([]string, error) {
	if schema != ApplicationSchema && !regexp.MustCompile(`^agent_orchestrator_test_[a-z0-9_]+$`).MatchString(schema) {
		return nil, fmt.Errorf("unsupported application schema")
	}
	names, err := fs.Glob(migrations.Up, "*.up.sql")
	if err != nil {
		return nil, err
	}
	var applied []string
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "agent-orchestrator/migrate/"+schema).Error; err != nil {
			return err
		}
		quoted := pgx.Identifier{schema}.Sanitize()
		if err := tx.Exec("CREATE SCHEMA IF NOT EXISTS " + quoted).Error; err != nil {
			return err
		}
		if err := tx.Exec("SET LOCAL search_path TO " + quoted).Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY,sha256 text NOT NULL,applied_at timestamptz NOT NULL DEFAULT clock_timestamp())`).Error; err != nil {
			return err
		}
		var rows []struct {
			Version string
			SHA256  string
		}
		if err := tx.Table("schema_migrations").Find(&rows).Error; err != nil {
			return err
		}
		saved := map[string]string{}
		for _, row := range rows {
			saved[row.Version] = row.SHA256
		}
		for _, name := range names {
			data, err := migrations.Up.ReadFile(name)
			if err != nil {
				return err
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(data))
			if previous, exists := saved[name]; exists {
				if previous != digest {
					return fmt.Errorf("applied migration checksum changed: %s", name)
				}
				delete(saved, name)
				continue
			}
			sql := strings.TrimSpace(string(data))
			if !strings.HasPrefix(sql, "BEGIN;") || !strings.HasSuffix(sql, "COMMIT;") {
				return fmt.Errorf("migration requires transaction envelope: %s", name)
			}
			sql = strings.TrimSuffix(strings.TrimPrefix(sql, "BEGIN;"), "COMMIT;")
			if err := tx.Exec(sql).Error; err != nil {
				return fmt.Errorf("apply migration %s: %w", name, err)
			}
			if err := tx.Exec("INSERT INTO schema_migrations(version,sha256) VALUES(?,?)", name, digest).Error; err != nil {
				return err
			}
			applied = append(applied, name)
		}
		if len(saved) > 0 {
			return fmt.Errorf("database contains migrations unknown to this binary")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return applied, nil
}
