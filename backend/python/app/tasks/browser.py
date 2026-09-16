"""Celery tasks: isolated browser-agent execution on the ``browser`` queue.

See ``docs/architecture/browser-worker-isolation.md``. Mirrors
``autopilot.run_application_agent``'s shape (``app/tasks/automation.py``):
persist an ``agent_runs`` row at start, run the agent inside ``asyncio.run``,
persist final status. Both tasks return the exact JSON body the API layer
used to build inline before dispatch moved here, so
``browser_agent_routes.py``'s response contracts do not change.
"""
from __future__ import annotations

import asyncio
import logging
from datetime import datetime, timezone
from typing import Optional

from app.celery_app import celery_app
from app.services.db import append_log, create_agent_run, update_agent_run

logger = logging.getLogger(__name__)


@celery_app.task(name="browser.run_agent", bind=True)
def run_agent(
    self,
    run_id: str,
    instruction: str,
    max_steps: int,
    owner_id: str,
    start_url: Optional[str] = None,
) -> dict:
    """Run one interactive browser-automation instruction in isolation.

    Persists an ``agent_runs`` row (run_type='browser_agent') so the
    already-durable cancellation/status paths (``run_control.py``) work
    regardless of which container executes this task. ``run_browser_agent``
    never raises for ordinary run failures (it always returns an
    ``AgentResult``); the ``except`` below only catches infrastructure-level
    failures (e.g. the LLM/browser stack itself blowing up outside that
    function's own error handling).
    """
    from app.services.browser_automation import run_browser_agent

    celery_task_id = self.request.id
    _persist_start(run_id, owner_id, celery_task_id, instruction, max_steps)
    try:
        result = asyncio.run(
            run_browser_agent(
                instruction,
                max_steps=max_steps,
                run_id=run_id,
                owner_id=owner_id,
                start_url=start_url,
            )
        )
    except Exception as exc:  # noqa: BLE001 - never lose the failure
        logger.exception("browser.run_agent %s failed", run_id)
        _persist_final(run_id, status="failed", error=str(exc))
        return {
            "success": False,
            "instruction": instruction,
            "summary": "The agent hit an error while browsing.",
            "visited_urls": [],
            "actions": [],
            "error": str(exc),
            "markdown": "",
        }

    _persist_final(
        run_id,
        status="completed" if result.success else "failed",
        error=result.error,
        result_payload={
            "success": result.success,
            "instruction": result.instruction,
            "summary": result.summary,
            "visited_urls": result.visited_urls,
            "actions": result.actions,
            "error": result.error,
        },
    )
    return {
        "success": result.success,
        "instruction": result.instruction,
        "summary": result.summary,
        "visited_urls": result.visited_urls,
        "actions": result.actions,
        "error": result.error,
        "markdown": result.to_markdown(),
    }


@celery_app.task(name="browser.stream_agent", bind=True)
def stream_agent(
    self,
    run_id: str,
    instruction: str,
    max_steps: int,
    owner_id: str,
    start_url: Optional[str] = None,
) -> dict:
    """Run the streaming browser agent, bridging step events over Redis Streams.

    ``python-ai``'s SSE handler (``browser_automation_stream_endpoint``)
    consumes ``browser-events:{run_id}`` via ``event_bus.consume_events`` and
    forwards each event to the client — this task never talks to the client
    directly, since it runs in a different container/process.
    """
    from app.services.browser_automation.agent import stream_browser_agent
    from app.services.event_bus import publish_event

    celery_task_id = self.request.id
    _persist_start(run_id, owner_id, celery_task_id, instruction, max_steps)
    stream_name = f"browser-events:{run_id}"

    async def _drive() -> None:
        async for event in stream_browser_agent(
            instruction,
            max_steps=max_steps,
            run_id=run_id,
            owner_id=owner_id,
            start_url=start_url,
        ):
            await publish_event(stream_name, str(event.get("type") or "event"), event)

    try:
        asyncio.run(_drive())
    except Exception as exc:  # noqa: BLE001 - never lose the failure
        logger.exception("browser.stream_agent %s failed", run_id)
        _persist_final(run_id, status="failed", error=str(exc))
        # The client-facing consumer only terminates on a "done"/"error"
        # event on the stream itself — an uncaught crash here must still
        # publish one, or the SSE handler hangs until its own timeout.
        _publish_terminal_error(stream_name, str(exc))
        return {"run_id": run_id, "status": "failed", "error": str(exc)}

    _persist_final(run_id, status="completed")
    return {"run_id": run_id, "status": "completed"}


def _publish_terminal_error(stream_name: str, message: str) -> None:
    async def _go() -> None:
        from app.services.event_bus import publish_event
        await publish_event(stream_name, "error", {"type": "error", "error": "browser_agent_failed", "message": message})
    _safe_async(_go())


def _persist_start(run_id: str, user_id: Optional[str], celery_task_id: Optional[str],
                   instruction: str, max_steps: int) -> None:
    """Record the start of a browser_agent run (best-effort)."""
    async def _go() -> None:
        await create_agent_run(
            run_id=run_id, user_id=user_id, run_type="browser_agent",
            config={"instruction": instruction, "max_steps": max_steps},
            celery_task_id=celery_task_id, engine="browser_agent",
        )
        await append_log(run_id, "START", "Browser agent starting")
    _safe_async(_go())


def _persist_final(run_id: str, status: str, error: Optional[str] = None,
                   result_payload: Optional[dict] = None) -> None:
    """Record the terminal status of a browser_agent run."""
    fields: dict = {"status": status, "progress": 100 if status == "completed" else 0}
    if error:
        fields["error"] = error
    if result_payload is not None:
        fields["result"] = result_payload
    if status in ("completed", "failed"):
        fields["completed_at"] = datetime.now(timezone.utc).isoformat()
    async def _go() -> None:
        await update_agent_run(run_id, **fields)
    _safe_async(_go())


def _safe_async(coro) -> None:
    """Run an async persistence coroutine to completion; swallow DB failures."""
    try:
        asyncio.run(coro)
    except Exception as exc:  # noqa: BLE001 - persistence must not break tasks
        logger.debug("browser task DB persist skipped (%s)", exc)
