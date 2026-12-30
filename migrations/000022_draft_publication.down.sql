BEGIN;
ALTER TABLE publication_operations DROP COLUMN draft_requested;
COMMIT;
