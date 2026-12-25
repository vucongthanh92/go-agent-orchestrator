BEGIN;
CREATE TABLE publication_operations (
    run_id uuid PRIMARY KEY REFERENCES runs(id),
    repository text NOT NULL,
    branch text NOT NULL,
    base_sha text NOT NULL,
    candidate_sha text NOT NULL,
    commit_sha text,
    pr_url text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(repository,branch)
);
CREATE TABLE webhook_deliveries(
    delivery_id text PRIMARY KEY,
    digest text NOT NULL,
    task_id uuid NOT NULL REFERENCES tasks(id),
    received_at timestamptz NOT NULL DEFAULT now()
);
COMMIT;
