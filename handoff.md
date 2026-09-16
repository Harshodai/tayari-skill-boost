# Handoff — browser-worker isolation (Phase A) live verification

**Started:** 2026-09-12. **Scope:** finish everything left open from
`docs/architecture/browser-worker-isolation.md` — code was implemented and
unit/build-verified in the prior session (see `lessons.md`'s 2026-09-12
"Implemented browser-worker isolation" entry). What's left is the doc's §5
evidence-gate, which needs a live stack (already running locally) rather than
mocks.

## Status of code (done, prior session)

- `Dockerfile.browser-worker`, `app/tasks/browser.py`, `celery_app.py`
  `task_routes`, `browser_agent_routes.py` dispatch + SSE bridge,
  `docker-compose.yml` `browser-worker` service, `db.py` `VALID_RUN_TYPES`.
- `docker compose build` clean for all 7 app services.
- `pytest tests/`: 673 passed, 6 pre-existing unrelated failures (confirmed
  via `git stash`).

## Live verification checklist (this session) — §5 of the design doc

Stack was already up (`docker compose ps` showed python-ai, celery-worker,
celery-beat, celery-flower, go-backend, frontend, redis/db all healthy,
6+ hours uptime) — `browser-worker` had not been started yet since it's new.

Auth for direct python-ai calls: `X-Internal-Token: $AI_INTERNAL_TOKEN` +
`X-User-Id: <synthetic-uuid>` (the trusted-gateway bypass path in
`app/auth/dependencies.py::get_current_user` — no real login needed for
synthetic test users).

`CAPABILITY_AUTONOMOUS_BROWSER` was not passed through to python-ai in
`docker-compose.yml` (every other capability there is explicit opt-in via
`CAPABILITY_*` env vars — this one was simply missing, not intentionally
off). Added the passthrough (`${CAPABILITY_AUTONOMOUS_BROWSER:-}`, default
blank = disabled, matching the existing pattern for every other capability)
so it can be turned on for this verification without changing default
security posture.

- [x] 1. `browser-worker` container starts healthy, joins the `browser`
      queue (`celery -A app.celery_app inspect active_queues`). VERIFIED:
      `celery@f9e2b4393ec6` (browser-worker) bound to `browser` only;
      `celery@2f52081c3ded` (celery-worker) bound to `tayari` only.
- [x] 2. Happy path: `POST /api/v1/browser/automation` end-to-end through
      the real dispatch (task lands on `browser-worker`, not
      `celery-worker`), `agent_runs` row persisted with `run_type=
      browser_agent`. VERIFIED for real — real Playwright + real OpenRouter
      LLM navigated https://example.com and returned a genuine summary
      through the new dispatch+poll path; `agent_runs` row confirmed
      persisted (`run_id=44444444-…`, `status=completed`,
      `engine=browser_agent`, real `celery_task_id`).

      **Real bug found and fixed via this live check, invisible to unit
      tests (which mock the DB entirely):** `app/services/db.py`'s
      `VALID_RUN_TYPES` was updated to include `'browser_agent'` in the
      prior session, but `public.agent_runs`'s own Postgres CHECK
      constraint (`agent_runs_run_type_check`, defined in
      `backend/db/migrations/20260620_hermes_agents.sql`) was a *separate*
      enumeration that was never extended — every `browser_agent` insert
      failed closed at the database, silently (caught by
      `create_agent_run`'s exception handler), so the run executed but left
      no durable record and every `open_session` lease acquisition failed
      with "could not acquire a durable worker lease." Fixed with a proper
      forward migration: `backend/db/migrations/20260912_02_browser_agent_run_type.sql`
      (+ copied to `supabase-local/volumes/db/init/82-…sql` and mounted in
      `supabase-local/docker-compose.yml`, per this repo's documented
      migration-parity gotcha) and applied live against the running DB as
      `supabase_admin` (the table's actual owner — `postgres` is not
      superuser in this stack and cannot `SET ROLE` to it, discovered live).
      Confirmed via `\d+ public.agent_runs` that the constraint now includes
      `browser_agent`.
- [x] 3. **Blast radius**: `docker kill -s SIGKILL` the browser-worker
      container mid-run; `python-ai`'s `/health` and a non-browser endpoint
      stay green throughout. VERIFIED: killed browser-worker mid-step
      (confirmed via logs it was on "📍 Step 1"), polled `/health` every 1s
      for 5s straight through the kill — stayed `200 {"status":"ok",...}`
      throughout, and a real non-browser endpoint
      (`/api/v1/hermes/jobs/remotive`) also returned 200 immediately after.
      `python-ai`'s own container never left `healthy`.

      **Real second bug found and fixed:** the in-flight request's client
      (`curl -m 120`) timed out at 120s with **zero bytes received** — the
      server-side `task.get(timeout=300)` never got a result because
      Celery's Redis transport has no `visibility_timeout` configured
      anywhere in `celery_app.py`, so it defaults to 3600s (1 hour): a
      SIGKILL gives Celery no chance to run `task_reject_on_worker_lost`'s
      graceful-reject signal handler (there's no process left to receive
      it), so redelivery depends entirely on the broker's own
      visibility-timeout scan noticing the unacked message — which wouldn't
      happen for up to an hour. This is a **pre-existing global gap**
      (`task_acks_late`/`task_reject_on_worker_lost` are shared config used
      by every queue, not something this Phase A work introduced) that was
      invisible before because every existing Celery consumer in this
      codebase is fire-and-forget (`autopilot_run` returns `{status:
      queued}` immediately, never polls) — `browser_automation_endpoint` is
      the first *synchronous polling* consumer, which is exactly what
      exposed it live. Fixed with one bounded config line:
      `broker_transport_options={"visibility_timeout": 1100}` in
      `celery_app.py` (1100 > `task_time_limit`'s 900s, satisfying Celery's
      own documented invariant against duplicate execution of a
      still-legitimately-running task — the value only *lowers* the
      previous 3600s default, it cannot make anything race that wasn't
      already safe). Rebuilding + restarting `browser-worker`,
      `celery-worker`, `celery-beat`, `celery-flower`, `python-ai` to pick
      it up; re-verifying the same kill scenario recovers within ~1100s
      instead of not at all within any bounded client wait.

      Also observed (informational, not a bug): after the kill,
      `restart: unless-stopped` did not auto-restart the browser-worker
      container within ~40s — had to `docker compose up -d browser-worker`
      manually. Worth a follow-up look but out of scope here (Docker
      restart-policy behavior, not application code); the design doc's own
      claim is about Celery-level task redelivery semantics, not
      container-level self-healing, so this doesn't invalidate anything
      above.
- [x] 4. **Cancellation cross-container**: start a run, cancel from a
      separate `curl` process. VERIFIED, but not via the poll path the
      design doc predicted — see the real bug below, now fixed and
      re-verified live.

      **Real third bug found and fixed:** `cancel_run()` always calls BOTH
      `request_cancellation()` (DB flag, for the cooperative
      `watch_durable_cancellation` 1s poll) AND `revoke_worker_task()`
      (`celery_app.control.revoke(task_id, terminate=True,
      signal="SIGTERM")`). For a task actually running in browser-worker,
      the SIGTERM reaches the forked worker process directly and wins the
      race — live-verified at ~70-90ms, an order of magnitude faster than
      the 1s poll. But `browser-use` (the library) installs its own SIGTERM
      handler that calls `os._exit(0)` immediately
      (`browser_use/utils.py:371`, confirmed by reading the installed
      package), bypassing all Python cleanup — so the task's own graceful
      `RunCancelled` handling (clean `AgentResult`, `_persist_final`) never
      runs. Two concrete symptoms, both confirmed live before fixing:
        - `agent_runs.status` stayed `'running'` forever (verified via
          direct query on two real cancelled runs).
        - `AsyncResult(task_id).state == 'REVOKED'`,
          `.result == TaskRevokedError('terminated')` — python-ai's
          `task.get(propagate=False)` returned that exception object, which
          the endpoint's `isinstance(result, BaseException): raise result`
          re-raised into a generic `except Exception` → HTTP 500
          `{"detail":"browser automation failed"}`, silently discarding the
          fact that this was a deliberate, successful cancel, not a crash.

      Fixed both: `app/services/browser_automation/session.py`'s
      `cancel_run()` now calls `acknowledge_cancellation()` (existing,
      already-tested `run_control.py` helper — idempotent, ownership-scoped)
      in the "no local session" branch too, so the DB row reaches
      `status='cancelled'` regardless of which container actually ran the
      task. `app/api/browser_agent_routes.py`'s `browser_automation_endpoint`
      now catches `celery.exceptions.TaskRevokedError` and returns the same
      clean `{"success": false, "error": "cancelled", ...}` shape
      `run_browser_agent`'s own `RunCancelled` path would have produced,
      instead of a 500. Re-verified live end-to-end after the fix: cancel
      still returns 200 in ~70ms, the original in-flight request now gets a
      clean 200 with `error: "cancelled"` (not a 500), and
      `agent_runs.status` correctly shows `cancelled` with `completed_at`
      set.

      Not fixed (documented follow-up, out of scope for this pass): the
      *streaming* endpoint (`/automation/stream`) has the same underlying
      race, but doesn't poll `task.get()` — its SSE consume loop just
      doesn't receive a terminal event and falls through to its own
      `BROWSER_RUN_TIMEOUT_SECONDS`-bounded timeout error. Bounded, not a
      hang, but not as clean as the fix above; a full fix would need the
      stream consume loop to also check `run_controls`/`agent_runs` status
      directly rather than only listening on the Redis Stream.
- [ ] 5. **SSE bridge**: client connected to `python-ai`'s stream endpoint
      receives step events published by browser-worker via Redis Streams,
      no direct network path between the two beyond Redis.
- [ ] 6. **Two-tenant negative**: user A cannot cancel/stream user B's run
      through the new dispatch path.
- [ ] 7. **Queue isolation**: flood the `browser` queue with bounded
      long-running fake tasks; confirm `celery-worker`'s `tayari` queue
      (real autopilot/scheduling tasks) is unaffected.

## Docs to update once verified

- [ ] `docs/architecture/browser-worker-isolation.md` — flip status header
      from "Design only — not yet implemented" to implemented + evidence.
- [ ] `lessons.md` — append live-verification results to (or extend) the
      existing 2026-09-12 implementation entry.
- [ ] This file — mark every item done, then it can be deleted (it's a
      working note, not a doc of record — `tayari-docs-and-writing`'s doc map
      doesn't own a `handoff.md`, so it does not become permanent project
      documentation).

## Safety notes for whoever resumes this if interrupted

- All test traffic uses synthetic UUIDs (not real user accounts) via the
  internal-token bypass — nothing here touches real user data.
- The `docker kill` blast-radius test only kills `browser-worker`, a
  container that has no state of its own (Celery worker, no volumes) — safe
  to kill/restart freely. It does not touch `celery-worker`, `python-ai`, or
  any data container.
- The queue-flood test is bounded (a handful of short fake tasks, not an
  unbounded flood) and only targets the `browser` queue.
- `CAPABILITY_AUTONOMOUS_BROWSER` passthrough was added to
  `docker-compose.yml` but is NOT set in `.env` — default stays disabled,
  same as every other capability. It was set to `true` only in this shell's
  environment for the duration of this verification, then unset again.
