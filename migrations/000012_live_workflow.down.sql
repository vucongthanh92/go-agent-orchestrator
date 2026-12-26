BEGIN;
DROP TRIGGER live_ready_guard ON runs;
DROP FUNCTION guard_live_ready();
DROP TABLE live_operations;
DROP TABLE live_workflows;
COMMIT;
