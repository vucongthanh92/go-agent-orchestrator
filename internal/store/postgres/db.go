package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open configures GORM over the PostgreSQL driver and verifies connectivity.
// Schema changes are applied through the repository's versioned migrations.
func Open(ctx context.Context, dsn string) (*gorm.DB, func() error, error) {
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, nil, errors.New("invalid PostgreSQL configuration")
	}
	if config.RuntimeParams["search_path"] == "" {
		config.RuntimeParams["search_path"] = ApplicationSchema
	}
	pool := stdlib.OpenDB(*config)
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		_ = pool.Close()
		return nil, nil, errors.New("invalid PostgreSQL configuration")
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.PingContext(pingCtx); err != nil {
		_ = pool.Close()
		return nil, nil, errors.New("could not connect to PostgreSQL")
	}
	return db, pool.Close, nil
}
