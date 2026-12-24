DO $$
DECLARE
    old_claim runs;
    new_claim runs;
BEGIN
    SELECT * INTO STRICT old_claim FROM runs WHERE worker_id IS NOT NULL;
    IF old_claim.fence_token <> 1 OR old_claim.state_version <> 1 OR old_claim.state <> 'PLANNING' THEN
        RAISE EXCEPTION 'invalid initial claim';
    END IF;
    IF renew_run_lease(old_claim.id, old_claim.worker_id, 1, 300) IS NULL THEN
        RAISE EXCEPTION 'active worker could not renew';
    END IF;
    IF EXISTS (SELECT 1 FROM finish_run_step(old_claim.id, old_claim.worker_id, 1, 0, 'WAITING_PLAN_APPROVAL')) THEN
        RAISE EXCEPTION 'accepted stale state version';
    END IF;

    UPDATE runs SET lease_until = clock_timestamp() - interval '1 second' WHERE id = old_claim.id;
    IF renew_run_lease(old_claim.id, old_claim.worker_id, 1, 300) IS NOT NULL OR
       EXISTS (SELECT 1 FROM finish_run_step(old_claim.id, old_claim.worker_id, 1, 1, 'WAITING_PLAN_APPROVAL')) THEN
        RAISE EXCEPTION 'accepted update from expired lease';
    END IF;
    IF EXISTS (SELECT 1 FROM claim_run('replacement', 300)) THEN
        RAISE EXCEPTION 'expired lease released project before reconciliation';
    END IF;

    -- Fixture-only simulation of reconciliation after runtime stop.
    UPDATE runs SET worker_id = NULL, lease_until = NULL, state = 'QUEUED'
        WHERE id = old_claim.id;
    SELECT * INTO STRICT new_claim FROM claim_run(old_claim.worker_id, 300);
    IF new_claim.id <> old_claim.id OR new_claim.fence_token <> 2 THEN
        RAISE EXCEPTION 'claim did not advance fencing token';
    END IF;
    IF renew_run_lease(old_claim.id, old_claim.worker_id, 1, 300) IS NOT NULL OR
       EXISTS (SELECT 1 FROM finish_run_step(old_claim.id, old_claim.worker_id, 1,
           new_claim.state_version, 'WAITING_PLAN_APPROVAL')) THEN
        RAISE EXCEPTION 'accepted stale fence after reclaim with same worker ID';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM finish_run_step(new_claim.id, new_claim.worker_id, 2,
           new_claim.state_version, 'WAITING_PLAN_APPROVAL') WHERE worker_id IS NULL) THEN
        RAISE EXCEPTION 'valid fenced transition failed';
    END IF;
    IF (SELECT count(*) FROM audit_events WHERE run_id = new_claim.id) <> 3 THEN
        RAISE EXCEPTION 'unexpected audit events';
    END IF;
END;
$$;
