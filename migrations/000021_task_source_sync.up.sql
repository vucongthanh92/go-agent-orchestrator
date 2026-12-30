BEGIN;
CREATE TABLE task_source_sync (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 project_id uuid NOT NULL,
 provider text NOT NULL,
 cloud_id text NOT NULL,
 external_id bigint NOT NULL,
 source_id uuid REFERENCES incoming_sources(id),
 periodic boolean NOT NULL DEFAULT false,
 requested boolean NOT NULL DEFAULT false,
 next_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 lease_until timestamptz,
 fence bigint NOT NULL DEFAULT 0,
 cursor_after bigint NOT NULL DEFAULT 0,
 cursor_through bigint NOT NULL DEFAULT 0,
 cursor_token text NOT NULL DEFAULT '',
 last_result text NOT NULL DEFAULT '' CHECK (last_result IN ('','progress','complete','unavailable')),
 last_checked_at timestamptz,
 UNIQUE (project_id,provider),
 FOREIGN KEY (project_id,provider) REFERENCES task_source_connections(project_id,provider)
);
CREATE INDEX task_source_sync_due ON task_source_sync(next_at) WHERE (requested OR periodic);
COMMIT;
