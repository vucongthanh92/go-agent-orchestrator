BEGIN;
CREATE TABLE run_verifications(
    run_id uuid PRIMARY KEY REFERENCES runs(id),
    fence_token bigint NOT NULL,
    candidate_sha text NOT NULL,
    tests_digest text NOT NULL,
    passed boolean NOT NULL,
    evidence jsonb NOT NULL
);

CREATE OR REPLACE FUNCTION claim_run(p_worker text, p_lease_seconds integer)
RETURNS SETOF runs LANGUAGE plpgsql AS $$
DECLARE
    claimed runs;
BEGIN
    IF p_worker IS NULL OR btrim(p_worker) = '' OR
       p_lease_seconds IS NULL OR p_lease_seconds NOT BETWEEN 1 AND 300 THEN
        RAISE EXCEPTION 'invalid worker or lease duration' USING ERRCODE = '22023';
    END IF;

    -- Lock a project as well as its candidate run to serialize claims within it.
    SELECT r.* INTO claimed
    FROM runs r JOIN projects p ON p.id = r.project_id
    WHERE p.enabled AND r.state IN ('QUEUED', 'TEST_DESIGN', 'RETRYING')
      AND r.next_run_at <= clock_timestamp()
      AND (r.deadline_at IS NULL OR r.deadline_at > clock_timestamp())
      AND r.cancel_requested_at IS NULL AND r.worker_id IS NULL
      AND NOT EXISTS (
          SELECT 1 FROM runs occupied JOIN tasks owner_task ON owner_task.id=occupied.task_id
          WHERE occupied.worker_id IS NOT NULL
            AND owner_task.owner_id=(SELECT owner_id FROM tasks WHERE id=r.task_id)
      )
      AND NOT EXISTS (
          SELECT 1 FROM runs active JOIN projects ap ON ap.id=active.project_id
          WHERE ap.canonical_url=p.canonical_url AND active.worker_id IS NOT NULL
      )
    ORDER BY r.next_run_at, r.queued_at, r.id
    LIMIT 1 FOR UPDATE OF p, r SKIP LOCKED;
    IF NOT FOUND THEN RETURN; END IF;
    IF NOT pg_try_advisory_xact_lock(hashtextextended('repo/'||(SELECT canonical_url FROM projects WHERE id=claimed.project_id),0))
        OR NOT pg_try_advisory_xact_lock(hashtextextended('owner/'||(SELECT owner_id::text FROM tasks WHERE id=claimed.task_id),0)) THEN
        RETURN;
    END IF;
    -- A prior claim may have committed after the selection snapshot started.
    IF EXISTS (SELECT 1 FROM runs active JOIN projects ap ON ap.id=active.project_id JOIN tasks at ON at.id=active.task_id
        WHERE active.worker_id IS NOT NULL AND
            (ap.canonical_url=(SELECT canonical_url FROM projects WHERE id=claimed.project_id)
            OR at.owner_id=(SELECT owner_id FROM tasks WHERE id=claimed.task_id))) THEN
        RETURN;
    END IF;

    UPDATE runs SET worker_id = p_worker,
        lease_until = clock_timestamp() + make_interval(secs => p_lease_seconds),
        fence_token = fence_token + 1, state_version = state_version + 1,
        state = CASE WHEN state = 'QUEUED' THEN 'PLANNING' WHEN state = 'TEST_DESIGN' THEN 'TEST_DESIGN' ELSE 'IMPLEMENTING' END,
        updated_at = clock_timestamp()
    WHERE id = claimed.id RETURNING * INTO claimed;

    INSERT INTO audit_events (id, run_id, actor_type, actor_id, event_type, state_version)
    VALUES (gen_random_uuid(), claimed.id, 'worker', p_worker, 'RUN_CLAIMED', claimed.state_version);
    RETURN NEXT claimed;
END;
$$;

CREATE OR REPLACE FUNCTION renew_run_lease(p_run uuid, p_worker text, p_fence bigint, p_lease_seconds integer)
RETURNS timestamptz LANGUAGE plpgsql AS $$
DECLARE
    renewed timestamptz;
BEGIN
    IF p_lease_seconds IS NULL OR p_lease_seconds NOT BETWEEN 1 AND 300 THEN
        RAISE EXCEPTION 'invalid lease duration' USING ERRCODE = '22023';
    END IF;
    -- Check wall time after obtaining the row lock, including after a lock wait.
    PERFORM 1 FROM runs WHERE id = p_run FOR UPDATE;
    UPDATE runs SET lease_until = GREATEST(
        lease_until, clock_timestamp() + make_interval(secs => p_lease_seconds)
    ), updated_at = clock_timestamp()
    WHERE id = p_run AND worker_id = p_worker AND fence_token = p_fence
      AND lease_until > clock_timestamp() AND cancel_requested_at IS NULL
      AND (deadline_at IS NULL OR deadline_at > clock_timestamp())
    RETURNING lease_until INTO renewed;
    RETURN renewed;
END;
$$;

-- Finish the leased planning/implementation slice. The caller must have
-- verified runtime termination before invoking this releasing transition.
CREATE OR REPLACE FUNCTION finish_run_step(
    p_run uuid, p_worker text, p_fence bigint, p_version bigint, p_next_state text
) RETURNS SETOF runs LANGUAGE plpgsql AS $$
DECLARE
    changed runs;
BEGIN
    PERFORM 1 FROM runs WHERE id = p_run FOR UPDATE;
    IF p_next_state='READY_FOR_PR' THEN
        IF NOT EXISTS(
            SELECT 1 FROM runs r JOIN run_verifications v ON v.run_id=r.id
            WHERE r.id=p_run AND r.worker_id=p_worker AND r.fence_token=p_fence
                AND r.state_version=p_version AND r.state='IMPLEMENTING'
                AND r.lease_until>clock_timestamp() AND r.cancel_requested_at IS NULL
                AND (r.deadline_at IS NULL OR r.deadline_at>clock_timestamp())
                AND v.fence_token=p_fence AND v.candidate_sha=r.candidate_sha
                AND v.tests_digest=r.tests_digest AND v.passed
        ) THEN RETURN; END IF;
        UPDATE runs SET state='VERIFYING',state_version=state_version+1 WHERE id=p_run;
        INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
            SELECT gen_random_uuid(),id,'worker',p_worker,'VERIFICATION_PASSED',state_version FROM runs WHERE id=p_run;
        UPDATE runs SET state='REVIEWING',state_version=state_version+1 WHERE id=p_run;
        INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
            SELECT gen_random_uuid(),id,'worker',p_worker,'REVIEW_PASSED',state_version FROM runs WHERE id=p_run;
        p_version:=p_version+2;
    END IF;
    UPDATE runs SET state = p_next_state, state_version = state_version + 1,
        worker_id = NULL, lease_until = NULL, updated_at = clock_timestamp()
    WHERE id = p_run AND worker_id = p_worker AND fence_token = p_fence
      AND state_version = p_version AND lease_until > clock_timestamp()
      AND cancel_requested_at IS NULL
      AND (deadline_at IS NULL OR deadline_at > clock_timestamp())
      AND (
          (state = 'PLANNING' AND p_next_state IN ('WAITING_PLAN_APPROVAL', 'NEEDS_HUMAN')) OR
          (state = 'TEST_DESIGN' AND p_next_state IN ('WAITING_TEST_APPROVAL', 'NEEDS_HUMAN')) OR
          (state = 'IMPLEMENTING' AND p_next_state IN ('VERIFYING', 'NEEDS_HUMAN')) OR
          (state = 'REVIEWING' AND p_next_state = 'READY_FOR_PR' AND EXISTS
            (SELECT 1 FROM run_verifications v WHERE v.run_id = p_run AND v.fence_token = p_fence
             AND v.candidate_sha = runs.candidate_sha AND v.tests_digest = runs.tests_digest AND v.passed))
      )
    RETURNING * INTO changed;
    IF NOT FOUND THEN
        IF p_next_state='READY_FOR_PR' THEN
            RAISE EXCEPTION 'verification transition expired' USING ERRCODE='40001';
        END IF;
        RETURN;
    END IF;

    INSERT INTO audit_events (id, run_id, actor_type, actor_id, event_type, state_version)
    VALUES (gen_random_uuid(), changed.id, 'worker', p_worker, 'RUN_STEP_FINISHED', changed.state_version);
    RETURN NEXT changed;
END;
$$;

COMMIT;
