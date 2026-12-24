BEGIN;
DROP FUNCTION finish_run_step(uuid, text, bigint, bigint, text);
DROP FUNCTION renew_run_lease(uuid, text, bigint, integer);
DROP FUNCTION claim_run(text, integer);
DROP INDEX runs_one_claim_per_project_idx;
COMMIT;
