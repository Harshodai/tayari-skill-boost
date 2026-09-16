"""Browser-worker isolation proof tests.

Companion to test_worker_idempotency.py, scoped to the new browser-worker
container introduced by docs/architecture/browser-worker-isolation.md. Proves:

1. Queue isolation: `browser.*` tasks route to the `browser` queue and never
   to `tayari` — this is what actually prevents a browser-run flood from
   starving celery-worker's autopilot/scheduling tasks (§4 step 5, §5
   "Queue isolation").
2. Crash resilience: `browser.run_agent` / `browser.stream_agent` never raise
   out of the task even when the underlying agent call blows up — they
   always persist a 'failed' status and return/publish a well-formed error,
   so a crashed browser-worker container leaves a recoverable record rather
   than a task Celery silently drops (§5 "Blast radius").
3. Cancellation is provider-agnostic: the exact same `run_control`
   request_cancellation + revoke_worker_task pair used by
   `autopilot.run_application_agent` (proven in test_worker_idempotency.py)
   works for a browser_agent run's celery_task_id — no code path assumes
   which container the task ran in (§5 "Cancellation still works
   cross-container").
4. SSE bridge: `browser.stream_agent` publishes every step event (and a
   terminal error on crash) to `browser-events:{run_id}` via the existing
   Redis Streams event bus, which is the entire contract the SSE endpoint
   depends on (§5 "SSE bridge").

All tests run fully in-process with mocked DB/Celery broker/Redis. No network
connection is required.
"""
from __future__ import annotations

import asyncio
import json
from unittest.mock import AsyncMock, MagicMock, patch

import pytest

pytest.importorskip("celery")

from app.celery_app import celery_app
from app.tasks import browser as browser_task


# ---------------------------------------------------------------------------
# Fixtures
# ---------------------------------------------------------------------------

@pytest.fixture(autouse=True)
def eager_celery():
    """Run Celery tasks synchronously in-process (no broker needed)."""
    celery_app.conf.task_always_eager = True
    celery_app.conf.task_eager_propagates = True
    yield
    celery_app.conf.task_always_eager = False
    celery_app.conf.task_eager_propagates = False


@pytest.fixture(autouse=True)
def no_db(monkeypatch):
    """Force DATABASE_URL to empty so every DB helper is a no-op."""
    monkeypatch.setenv("DATABASE_URL", "")
    import app.services.db as db_mod
    db_mod._pool = None
    db_mod._pool_checked = False


class _FakeAgentResult:
    def __init__(self, success=True, error=None):
        self.success = success
        self.instruction = "Apply to the job"
        self.summary = "Applied." if success else "Failed."
        self.visited_urls = ["https://jobs.example.com/1"]
        self.actions = ["clicked apply"]
        self.error = error

    def to_markdown(self):
        return f"**{'Completed' if self.success else 'Failed'}**"


# ---------------------------------------------------------------------------
# Test 1 — browser.* tasks are queue-isolated from `tayari`
# ---------------------------------------------------------------------------

def test_browser_tasks_route_to_browser_queue_only():
    """browser.run_agent / browser.stream_agent never land on `tayari`.

    This is what actually stops a flood of browser runs from starving
    celery-worker's autopilot/scheduling tasks on the shared `tayari` queue
    — declaring a second container is not enough on its own without this.
    """
    for task_name in ("browser.run_agent", "browser.stream_agent"):
        route = celery_app.amqp.router.route({}, task_name)
        assert route["queue"].name == "browser"

    # An unrelated existing task must be unaffected by the new route.
    route = celery_app.amqp.router.route({}, "autopilot.run_application_agent")
    assert route["queue"].name == "tayari"


def test_browser_tasks_inherit_global_worker_guarantees():
    """browser-worker gets the same crash/redelivery contract as celery-worker.

    task_routes only changes *which queue* a task lands on — it must not
    opt the browser queue out of task_acks_late / task_reject_on_worker_lost,
    or a browser-worker crash mid-run would silently drop the task instead
    of redelivering it.
    """
    assert celery_app.conf.task_acks_late is True
    assert celery_app.conf.task_reject_on_worker_lost is True
    assert celery_app.conf.worker_prefetch_multiplier == 1


# ---------------------------------------------------------------------------
# Test 2 — browser.run_agent never raises; always persists + returns failure
# ---------------------------------------------------------------------------

def test_run_agent_happy_path_persists_and_returns_result_shape():
    """Successful run: persisted as 'completed', returns the exact JSON body
    browser_automation_endpoint used to build inline before dispatch moved
    here (success/instruction/summary/visited_urls/actions/error/markdown).
    """
    fake_result = _FakeAgentResult(success=True)
    persisted = {}

    async def fake_run_browser_agent(*args, **kwargs):
        return fake_result

    async def fake_update_agent_run(run_id, **fields):
        persisted.update(fields)
        return True

    with patch("app.services.browser_automation.run_browser_agent", new=fake_run_browser_agent), \
         patch.object(browser_task, "create_agent_run", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "append_log", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "update_agent_run", new=fake_update_agent_run):
        result = browser_task.run_agent.apply(
            args=("run-happy-001", "Apply to the job", 10, "u1"),
        ).get()

    assert result == {
        "success": True,
        "instruction": "Apply to the job",
        "summary": "Applied.",
        "visited_urls": ["https://jobs.example.com/1"],
        "actions": ["clicked apply"],
        "error": None,
        "markdown": "**Completed**",
    }
    assert persisted["status"] == "completed"
    assert persisted["progress"] == 100


def test_run_agent_crash_persists_failed_and_returns_error_body_not_raise():
    """An infra-level crash inside run_browser_agent (not an ordinary run
    failure, which run_browser_agent already turns into a False AgentResult)
    must not propagate out of the Celery task — a browser-worker container
    that OOM-kills mid-run must leave a recoverable 'failed' record, not an
    unhandled task exception the broker has to guess about.
    """
    persisted = {}

    async def fake_run_browser_agent(*args, **kwargs):
        raise RuntimeError("Chromium crashed: target closed")

    async def fake_update_agent_run(run_id, **fields):
        persisted.update(fields)
        return True

    with patch("app.services.browser_automation.run_browser_agent", new=fake_run_browser_agent), \
         patch.object(browser_task, "create_agent_run", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "append_log", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "update_agent_run", new=fake_update_agent_run):
        result = browser_task.run_agent.apply(
            args=("run-crash-002", "Apply to the job", 10, "u1"),
        ).get()

    assert result["success"] is False
    assert "Chromium crashed" in result["error"]
    assert persisted["status"] == "failed"
    assert "Chromium crashed" in persisted["error"]


# ---------------------------------------------------------------------------
# Test 3 — cancellation is identical regardless of which worker ran the task
# ---------------------------------------------------------------------------

def test_browser_run_cancellation_uses_same_durable_path_as_autopilot():
    """request_cancellation + revoke_worker_task work unchanged for a
    browser_agent run's celery_task_id — proving no code path assumes
    anything about *which* container (celery-worker vs browser-worker)
    executed the task. Mirrors test_worker_cancellation_stops_work but for
    the browser_agent run_type this plan introduces.
    """
    import app.services.run_control as rc

    run_id = "browser-cancel-run-001"
    user_id = "u-cancel"
    celery_task_id = "browser-task-id-xyz"

    mock_conn_cancel = AsyncMock()
    mock_conn_cancel.fetchval = AsyncMock(return_value=run_id)
    mock_pool_cancel = MagicMock()
    mock_pool_cancel.acquire = MagicMock(
        return_value=AsyncMock(__aenter__=AsyncMock(return_value=mock_conn_cancel),
                               __aexit__=AsyncMock(return_value=False))
    )

    mock_conn_revoke = AsyncMock()
    mock_conn_revoke.fetchval = AsyncMock(return_value=celery_task_id)
    mock_pool_revoke = MagicMock()
    mock_pool_revoke.acquire = MagicMock(
        return_value=AsyncMock(__aenter__=AsyncMock(return_value=mock_conn_revoke),
                               __aexit__=AsyncMock(return_value=False))
    )

    revoke_mock = MagicMock()

    with patch.object(rc, "get_pool", AsyncMock(return_value=mock_pool_cancel)), \
         patch.object(celery_app.control, "revoke", revoke_mock):
        cancelled = asyncio.run(rc.request_cancellation(run_id, user_id, "test_requested"))
    assert cancelled is True

    with patch.object(rc, "get_pool", AsyncMock(return_value=mock_pool_revoke)), \
         patch.object(celery_app.control, "revoke", revoke_mock), \
         patch.object(rc, "emit_run_event", AsyncMock(return_value=True)):
        revoked = asyncio.run(rc.revoke_worker_task(run_id, user_id))

    assert revoked is True
    # celery_app.control.revoke targets a task ID on the broker, not a
    # specific container — the same call shape works whether that task ID
    # is currently executing in celery-worker or browser-worker.
    revoke_mock.assert_called_once_with(celery_task_id, terminate=True, signal="SIGTERM")


# ---------------------------------------------------------------------------
# Test 4 — SSE bridge: stream_agent publishes events / a terminal error
# ---------------------------------------------------------------------------

def test_stream_agent_publishes_each_step_event_to_run_scoped_stream():
    """Every event stream_browser_agent yields is published to
    `browser-events:{run_id}` — the exact contract
    browser_automation_stream_endpoint's consume_events loop depends on.
    """
    events = [
        {"type": "screenshot", "step": 1, "data": "aGVsbG8="},
        {"type": "done", "result": "**Completed**"},
    ]

    async def fake_stream_browser_agent(*args, **kwargs):
        for event in events:
            yield event

    published = []

    async def fake_publish_event(stream, event_type, data, r=None):
        published.append((stream, event_type, data))
        return "1-0"

    with patch("app.services.browser_automation.agent.stream_browser_agent", new=fake_stream_browser_agent), \
         patch("app.services.event_bus.publish_event", new=fake_publish_event), \
         patch.object(browser_task, "create_agent_run", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "append_log", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "update_agent_run", new=AsyncMock(return_value=True)):
        result = browser_task.stream_agent.apply(
            args=("run-sse-001", "Apply to the job", 10, "u1"),
        ).get()

    assert result == {"run_id": "run-sse-001", "status": "completed"}
    assert [p[0] for p in published] == ["browser-events:run-sse-001"] * 2
    assert [p[1] for p in published] == ["screenshot", "done"]
    assert published[0][2] == events[0]
    assert published[1][2] == events[1]


def test_stream_agent_crash_publishes_terminal_error_so_sse_client_never_hangs():
    """If the browser loop blows up before yielding its own terminal event,
    stream_agent must still publish one 'error' event on the stream — the
    SSE handler's consume loop only ever exits on a 'done'/'error' type; an
    uncaught crash with no terminal event would hang the client until its
    own bounded timeout instead of failing fast.
    """
    async def fake_stream_browser_agent(*args, **kwargs):
        raise RuntimeError("browser-worker OOM")
        yield  # pragma: no cover - makes this an async generator

    published = []

    async def fake_publish_event(stream, event_type, data, r=None):
        published.append((stream, event_type, data))
        return "1-0"

    with patch("app.services.browser_automation.agent.stream_browser_agent", new=fake_stream_browser_agent), \
         patch("app.services.event_bus.publish_event", new=fake_publish_event), \
         patch.object(browser_task, "create_agent_run", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "append_log", new=AsyncMock(return_value=True)), \
         patch.object(browser_task, "update_agent_run", new=AsyncMock(return_value=True)):
        result = browser_task.stream_agent.apply(
            args=("run-sse-crash-001", "Apply to the job", 10, "u1"),
        ).get()

    assert result["status"] == "failed"
    assert published, "a terminal error event must reach the stream even on a hard crash"
    stream, event_type, data = published[-1]
    assert stream == "browser-events:run-sse-crash-001"
    assert event_type == "error"
    assert data["type"] == "error"
    assert data["error"] == "browser_agent_failed"


# ---------------------------------------------------------------------------
# Test 5 — browser_agent is a valid, persistable run_type
# ---------------------------------------------------------------------------

def test_browser_agent_is_a_valid_run_type():
    from app.services.db import VALID_RUN_TYPES
    assert "browser_agent" in VALID_RUN_TYPES
