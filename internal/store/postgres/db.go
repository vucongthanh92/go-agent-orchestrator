package postgres

import (
	"context"
	"errors"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open configures GORM over the PostgreSQL driver and verifies connectivity.
// Schema changes are applied through the repository's versioned migrations.
func Open(ctx context.Context, dsn string) (*gorm.DB, func() error, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, nil, errors.New("invalid PostgreSQL configuration")
	}
	pool, err := db.DB()
	if err != nil {
		return nil, nil, errors.New("could not initialize PostgreSQL pool")
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.PingContext(pingCtx); err != nil {
		_ = pool.Close()
		return nil, nil, errors.New("could not connect to PostgreSQL")
	}
	return db, pool.Close, nil
}
