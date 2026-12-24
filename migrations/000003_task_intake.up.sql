BEGIN;
CREATE TABLE task_intake (
    task_id uuid PRIMARY KEY REFERENCES tasks(id),
    initial_run_id uuid NOT NULL UNIQUE REFERENCES runs(id),
    request_payload jsonb NOT NULL
);
COMMIT;
