BEGIN;
ALTER TABLE publication_operations ADD COLUMN draft_requested boolean NOT NULL DEFAULT false;
COMMIT;
