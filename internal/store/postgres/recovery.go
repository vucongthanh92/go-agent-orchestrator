package postgres

import (
	"context"

	"gorm.io/gorm"
)

// QuarantineExpired fences orphaned work while preserving its project slot
// and quota reservation. Actual runtime teardown requires operator evidence.
func (s Leases) QuarantineExpired(ctx context.Context) (int64, error) {
	var affected int64
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Exec(`WITH lost AS (
		    UPDATE runs SET state='NEEDS_HUMAN',stop_reason='TERMINATION_UNCONFIRMED',
		        fence_token=fence_token+1,state_version=state_version+1,updated_at=clock_timestamp()
		    WHERE worker_id IS NOT NULL AND lease_until<=clock_timestamp()
		        AND state NOT IN ('NEEDS_HUMAN','CANCELLED','MERGED','FAILED')
		    RETURNING id,state_version
		)
		INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
		SELECT gen_random_uuid(),id,'system','recovery','RUN_QUARANTINED',state_version FROM lost`)
		affected = result.RowsAffected
		return result.Error
	})
	return affected, err
}
