BEGIN;

-- An expired lease still holds its slot until the old runtime is reconciled.
CREATE UNIQUE INDEX runs_one_claim_per_project_idx ON runs (project_id)
    WHERE worker_id IS NOT NULL;

CREATE FUNCTION claim_run(p_worker text, p_lease_seconds integer)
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
    WHERE p.enabled AND r.state IN ('QUEUED', 'RETRYING')
      AND r.next_run_at <= clock_timestamp()
      AND (r.deadline_at IS NULL OR r.deadline_at > clock_timestamp())
      AND r.cancel_requested_at IS NULL AND r.worker_id IS NULL
      AND NOT EXISTS (
          SELECT 1 FROM runs active
          WHERE active.project_id = r.project_id AND active.worker_id IS NOT NULL
      )
    ORDER BY r.next_run_at, r.queued_at, r.id
    LIMIT 1 FOR UPDATE OF p, r SKIP LOCKED;
    IF NOT FOUND THEN RETURN; END IF;
    -- A prior claim may have committed after the selection snapshot started.
    IF EXISTS (SELECT 1 FROM runs
        WHERE project_id = claimed.project_id AND worker_id IS NOT NULL) THEN
        RETURN;
    END IF;

    UPDATE runs SET worker_id = p_worker,
        lease_until = clock_timestamp() + make_interval(secs => p_lease_seconds),
        fence_token = fence_token + 1, state_version = state_version + 1,
        state = CASE WHEN state = 'QUEUED' THEN 'PLANNING' ELSE 'IMPLEMENTING' END,
        updated_at = clock_timestamp()
    WHERE id = claimed.id RETURNING * INTO claimed;

    INSERT INTO audit_events (id, run_id, actor_type, actor_id, event_type, state_version)
    VALUES (gen_random_uuid(), claimed.id, 'worker', p_worker, 'RUN_CLAIMED', claimed.state_version);
    RETURN NEXT claimed;
END;
$$;

CREATE FUNCTION renew_run_lease(p_run uuid, p_worker text, p_fence bigint, p_lease_seconds integer)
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
CREATE FUNCTION finish_run_step(
    p_run uuid, p_worker text, p_fence bigint, p_version bigint, p_next_state text
) RETURNS SETOF runs LANGUAGE plpgsql AS $$
DECLARE
    changed runs;
BEGIN
    PERFORM 1 FROM runs WHERE id = p_run FOR UPDATE;
    UPDATE runs SET state = p_next_state, state_version = state_version + 1,
        worker_id = NULL, lease_until = NULL, updated_at = clock_timestamp()
    WHERE id = p_run AND worker_id = p_worker AND fence_token = p_fence
      AND state_version = p_version AND lease_until > clock_timestamp()
      AND cancel_requested_at IS NULL
      AND (deadline_at IS NULL OR deadline_at > clock_timestamp())
      AND (
          (state = 'PLANNING' AND p_next_state IN ('WAITING_PLAN_APPROVAL', 'NEEDS_HUMAN')) OR
          (state = 'IMPLEMENTING' AND p_next_state IN ('VERIFYING', 'NEEDS_HUMAN'))
      )
    RETURNING * INTO changed;
    IF NOT FOUND THEN RETURN; END IF;

    INSERT INTO audit_events (id, run_id, actor_type, actor_id, event_type, state_version)
    VALUES (gen_random_uuid(), changed.id, 'worker', p_worker, 'RUN_STEP_FINISHED', changed.state_version);
    RETURN NEXT changed;
END;
$$;

COMMIT;
