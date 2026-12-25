BEGIN;
CREATE TABLE live_workflows(
 run_id uuid PRIMARY KEY REFERENCES runs(id),
 config_digest text NOT NULL,
 bundle jsonb NOT NULL DEFAULT '{}',
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE live_operations(
 run_id uuid NOT NULL REFERENCES runs(id),
 operation_key text NOT NULL,
 kind text NOT NULL CHECK(kind IN('model','verifier')),
 fence_token bigint NOT NULL,
 profile jsonb,
 input_digest text,
 parent_key text,
 status text NOT NULL CHECK(status IN('STARTED','STOPPED','FAILED','QUARANTINED')),
 session_id text,
 output_text text CHECK(octet_length(output_text)<=32768),
 reported_usage jsonb,
 started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 ended_at timestamptz,
 PRIMARY KEY(run_id,operation_key)
);
-- Keep the live READY gate independent of a worker's claimed success.
CREATE FUNCTION guard_live_ready() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE saved live_workflows;
BEGIN
 IF NEW.state <> 'READY_FOR_PR' OR OLD.state='READY_FOR_PR' THEN RETURN NEW; END IF;
 SELECT * INTO saved FROM live_workflows WHERE run_id=NEW.id;
 IF NOT FOUND THEN RETURN NEW; END IF;
 IF OLD.worker_id IS NULL OR OLD.lease_until<=clock_timestamp() OR NEW.cancel_requested_at IS NOT NULL
  OR saved.config_digest IS DISTINCT FROM saved.bundle->>'config_digest'
  OR saved.bundle->>'verified' IS DISTINCT FROM 'true'
  OR saved.bundle->>'plan_digest' IS DISTINCT FROM NEW.plan_digest
  OR saved.bundle->>'tests_digest' IS DISTINCT FROM NEW.tests_digest
  OR saved.bundle->>'candidate_digest' IS DISTINCT FROM NEW.candidate_sha
  OR saved.bundle->'review'->>'verdict' IS DISTINCT FROM 'approved'
  OR EXISTS(SELECT 1 FROM jsonb_array_elements(saved.bundle->'review'->'findings') f WHERE f->>'severity' IN('high','critical'))
  OR EXISTS(SELECT 1 FROM live_operations WHERE run_id=NEW.id AND status<>'STOPPED')
  OR (SELECT count(*) FROM live_operations WHERE run_id=NEW.id AND kind='verifier' AND status='STOPPED')<2
  OR NOT EXISTS(SELECT 1 FROM live_operations WHERE run_id=NEW.id AND kind='verifier' AND fence_token=NEW.fence_token AND status='STOPPED')
  OR NOT EXISTS(SELECT 1 FROM live_operations WHERE run_id=NEW.id AND operation_key IN('developer','developer-repair') AND fence_token=NEW.fence_token AND status='STOPPED' AND profile=saved.bundle->'primary')
  OR NOT EXISTS(SELECT 1 FROM live_operations WHERE run_id=NEW.id AND operation_key IN('reviewer','reviewer-repair') AND fence_token=NEW.fence_token AND status='STOPPED' AND profile=saved.bundle->'assistant') THEN
   RAISE EXCEPTION 'live verification evidence incomplete' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER live_ready_guard BEFORE UPDATE OF state ON runs FOR EACH ROW EXECUTE FUNCTION guard_live_ready();
COMMIT;
