BEGIN;
CREATE FUNCTION confirm_run_cancelled(p_run uuid, p_worker text, p_fence bigint)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE changed runs;
BEGIN
    PERFORM 1 FROM runs WHERE id=p_run FOR UPDATE;
    UPDATE runs SET state='CANCELLED', cancelled_at=clock_timestamp(),
        state_version=state_version+1, worker_id=NULL, lease_until=NULL,
        updated_at=clock_timestamp()
    WHERE id=p_run AND worker_id=p_worker AND fence_token=p_fence
        AND lease_until>clock_timestamp() AND cancel_requested_at IS NOT NULL
        AND state NOT IN ('MERGED','CANCELLED','FAILED')
    RETURNING * INTO changed;
    IF NOT FOUND THEN RETURN false; END IF;
    INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
    VALUES(gen_random_uuid(),p_run,'worker',p_worker,'RUN_CANCELLED',changed.state_version);
    RETURN true;
END;
$$;
COMMIT;
