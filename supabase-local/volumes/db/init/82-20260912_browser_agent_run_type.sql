-- Add 'browser_agent' to agent_runs.run_type's allowed set.
--
-- docs/architecture/browser-worker-isolation.md's Phase A persists an
-- agent_runs row (run_type='browser_agent') for every interactive
-- /api/v1/browser/automation* run dispatched to the new browser-worker
-- container. app/services/db.py's VALID_RUN_TYPES was updated to match, but
-- that is a Python-side guard only — this table's own CHECK constraint is a
-- separate enumeration that must be extended too, or every browser_agent
-- insert fails closed at the database (caught by create_agent_run's
-- exception handler, so the run silently gets no durable record instead of
-- erroring loudly — caught live via docker-kill/cancellation verification
-- against a running stack, not by unit tests, since app.services.db mocks
-- the DB entirely).
ALTER TABLE public.agent_runs
    DROP CONSTRAINT IF EXISTS agent_runs_run_type_check;

ALTER TABLE public.agent_runs
    ADD CONSTRAINT agent_runs_run_type_check
    CHECK (run_type IN (
        'autopilot', 'scrape',
        'application_agent', 'scheduled', 'browser_agent'));
