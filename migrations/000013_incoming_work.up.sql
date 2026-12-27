BEGIN;
CREATE TABLE incoming_sources (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(id),
    owner_id uuid NOT NULL REFERENCES users(id),
    provider text NOT NULL CHECK (provider IN ('github','jira')),
    origin text NOT NULL,
    container_id text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    UNIQUE(project_id,provider,origin,container_id)
);
CREATE TABLE incoming_deliveries (
    source_id uuid NOT NULL REFERENCES incoming_sources(id),
    delivery_id text NOT NULL CHECK (length(delivery_id) BETWEEN 1 AND 128),
    digest text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(source_id,delivery_id)
);
CREATE TABLE inbox_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL REFERENCES incoming_sources(id),
    external_id text NOT NULL,
    revision text NOT NULL,
    updated_at timestamptz NOT NULL,
    needs_sync boolean NOT NULL DEFAULT false,
    UNIQUE(source_id,external_id)
);
CREATE TABLE inbox_revisions (
    item_id uuid NOT NULL REFERENCES inbox_items(id),
    revision text NOT NULL,
    snapshot jsonb NOT NULL,
    updated_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(item_id,revision)
);
CREATE TABLE inbox_task_links (
    item_id uuid PRIMARY KEY REFERENCES inbox_items(id),
    revision text NOT NULL,
    task_id uuid NOT NULL UNIQUE REFERENCES tasks(id),
    request_key text NOT NULL,
    request_digest text NOT NULL,
    FOREIGN KEY(item_id,revision) REFERENCES inbox_revisions(item_id,revision)
);
CREATE INDEX inbox_source_updated ON inbox_items(source_id,updated_at DESC,id);
COMMIT;
