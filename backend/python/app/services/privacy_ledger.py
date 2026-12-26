"""Privacy Ledger \u2014 Jobscout AI Engine (Task 4.4 / Mission M3).

Every significant AI inference, data access, or external API call that touches
user PII must be recorded here. The ledger is append-only in Postgres and
surfaces in the user-facing Privacy Readiness panel.

Design:
  - Writes to `public.privacy_audit_log` (schema below).
  - Non-blocking: failures are logged but never raise \u2014 the application
    continues regardless of ledger health.
  - An append-only privacy audit ledger of AI inferences and data access
    events, surfaced to users via the Privacy Readiness panel.

SQL (run once, idempotent):

    CREATE TABLE IF NOT EXISTS public.privacy_audit_log (
        id          BIGSERIAL PRIMARY KEY,
        user_id     UUID NOT NULL,
        action      TEXT NOT NULL,          -- 'llm_inference' | 'data_export' | 'hermes_scrape' | ...
        resource    TEXT,                   -- endpoint or service name
        detail      JSONB DEFAULT '{}',     -- structured extra context (sanitised, no raw PII)
        created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
    );
    CREATE INDEX IF NOT EXISTS idx_pal_user_created ON public.privacy_audit_log (user_id, created_at DESC);
    ALTER TABLE public.privacy_audit_log ENABLE ROW LEVEL SECURITY;
    CREATE POLICY pal_own ON public.privacy_audit_log
        FOR SELECT USING (auth.uid() = user_id);
    -- Service role can INSERT; users can only SELECT their own rows.

Usage:
    from app.services.privacy_ledger import ledger
    await ledger.record(user_id="...", action="llm_inference", resource="/api/v1/resume/optimize")
"""
from __future__ import annotations

import asyncio
import json
import logging
import os
import uuid as uuid_lib
from collections import OrderedDict
from datetime import datetime, timezone
from typing import Any, Dict, Optional

logger = logging.getLogger(__name__)

# ---------------------------------------------------------------------------
# Database connection (requires asyncpg; there is no sync psycopg2 fallback —
# if asyncpg isn't installed or DATABASE_URL isn't set, _get_pool() returns
# None and record()/query_user_log() degrade to a no-op, per the
# non-blocking design above)
# ---------------------------------------------------------------------------
_ASYNCPG_AVAILABLE = False
try:
    import asyncpg  # noqa: F401
    _ASYNCPG_AVAILABLE = True
except ImportError:
    pass

_pool: Any = None  # asyncpg pool, lazily initialized
_pool_lock = asyncio.Lock()  # serializes concurrent lazy-init callers onto one pool

# Per-user in-memory ledger buffer for fallback when DB pool is not active.
_in_memory_logs: OrderedDict[str, list[dict[str, Any]]] = OrderedDict()
_MAX_IN_MEMORY_LOGS_PER_USER = 100
_MAX_TRACKED_USERS = 10_000  # ponytail: cap users, not entries, to keep memory bounded


def _touch_user(user_id: str) -> list[dict[str, Any]]:
    """Return (and refresh) a user's in-memory buffer."""
    # ponytail: move-to-end recency + eviction on a user key keeps
    # per-user isolation intact and bounds total tracked users.
    if user_id in _in_memory_logs:
        _in_memory_logs.move_to_end(user_id)
        return _in_memory_logs[user_id]
    if len(_in_memory_logs) >= _MAX_TRACKED_USERS:
        _in_memory_logs.popitem(last=False)
    _in_memory_logs[user_id] = []
    _in_memory_logs.move_to_end(user_id)
    return _in_memory_logs[user_id]


async def _get_pool() -> Any:
    """Lazily initialize asyncpg connection pool from DATABASE_URL.

    Guarded by a lock so concurrent first callers (e.g. several requests
    racing on startup) create exactly one pool instead of each opening its
    own and leaking connections.
    """
    global _pool
    if _pool is not None:
        return _pool
    if not _ASYNCPG_AVAILABLE:
        return None
    db_url = os.getenv("DATABASE_URL")
    if not db_url:
        return None
    async with _pool_lock:
        if _pool is not None:  # re-check: another caller may have won the race
            return _pool
        try:
            import asyncpg as apg  # noqa: F811
            _pool = await apg.create_pool(db_url, min_size=1, max_size=3, command_timeout=5)
            logger.info("[PrivacyLedger] asyncpg pool created")
        except Exception as exc:
            logger.warning("[PrivacyLedger] Failed to create asyncpg pool: %s", exc)
            _pool = None
    return _pool


# ---------------------------------------------------------------------------
# Public API
# ---------------------------------------------------------------------------

async def record(
    *,
    user_id: str,
    action: str,
    resource: Optional[str] = None,
    detail: Optional[Dict[str, Any]] = None,
) -> None:
    """
    Append one ledger entry. Non-blocking \u2014 failures are swallowed and logged.

    Args:
        user_id:  Authenticated user UUID.
        action:   Event type, e.g. 'llm_inference', 'data_export', 'hermes_scrape',
                  'account_delete', 'cover_letter_generate', 'ats_score'.
        resource: Endpoint or service name, e.g. '/api/v1/resume/optimize'.
        detail:   Sanitised JSONB payload \u2014 never include raw PII like email or resume text.
    """
    try:
        detail_json = json.dumps(detail or {})
    except (TypeError, ValueError) as exc:
        logger.warning(
            "[PrivacyLedger] detail payload not JSON-serializable, dropping entry: "
            "action=%s user=%s resource=%s error=%s", action, user_id, resource, exc
        )
        return
    created_at = datetime.now(timezone.utc)
    entry = {
        "id": str(uuid_lib.uuid4()),
        "user_id": user_id,
        "action": action,
        "resource": resource or "",
        "detail": detail or {},
        "created_at": created_at.isoformat(),
    }
    user_buffer = _touch_user(user_id)
    user_buffer.insert(0, entry)
    if len(user_buffer) > _MAX_IN_MEMORY_LOGS_PER_USER:
        user_buffer.pop()

    pool = await _get_pool()
    if pool is None:
        logger.debug(
            "[PrivacyLedger] Recorded in-memory log entry \u2014 action=%s user=%s resource=%s",
            action, user_id, resource
        )
        return

    sql = """
        INSERT INTO public.privacy_audit_log
            (user_id, action, resource, detail, created_at)
        VALUES ($1, $2, $3, $4::jsonb, $5)
    """
    try:
        async with pool.acquire() as conn:
            await conn.execute(sql, uuid_lib.UUID(user_id), action, resource, detail_json, created_at)
        # ponytail: the entry persisted — drop it from the buffer so the buffer
        # holds only entries whose database writes failed or remain pending.
        # query_user_log merges pending entries with DB rows, so a successful
        # write here must not leave a duplicate in results.
        user_buffer.pop(0)
    except Exception as exc:
        logger.warning("[PrivacyLedger] Failed to write DB ledger entry: %s", exc)


async def query_user_log(user_id: str, limit: int = 50) -> list:
    """
    Fetch the most recent ledger entries for a user.
    Used by the Privacy Readiness panel (/api/v1/privacy/ledger).
    """
    # ponytail: reading is not a recency-updating operation; privacy panel
    # scans should not promote a user to newest in the LRU cache.
    # The buffer holds only entries whose DB writes failed or remain pending,
    # so pending entries must be merged with the fetched rows rather than
    # replacing them (replacing would drop persisted entries).
    in_mem_filtered = list(_in_memory_logs.get(user_id, []))

    pool = await _get_pool()
    if pool is None:
        return in_mem_filtered[:limit]

    sql = """
        SELECT id, action, resource, detail, created_at
        FROM public.privacy_audit_log
        WHERE user_id = $1
        ORDER BY created_at DESC
        LIMIT $2
    """
    try:
        async with pool.acquire() as conn:
            rows = await conn.fetch(sql, uuid_lib.UUID(user_id), limit)
        db_logs = [
            {
                "id": str(row["id"]),
                "action": row["action"],
                "resource": row["resource"],
                "detail": row["detail"],
                "created_at": row["created_at"].isoformat(),
            }
            for row in rows
        ]
        db_ids = {log["id"] for log in db_logs}
        merged = db_logs + [entry for entry in in_mem_filtered if entry["id"] not in db_ids]
        merged.sort(key=lambda e: e["created_at"], reverse=True)
        return merged[:limit]
    except Exception as exc:
        logger.warning("[PrivacyLedger] Failed to query DB ledger, returning in-memory: %s", exc)
        return in_mem_filtered[:limit]


async def clear_user_log(user_id: str) -> None:
    """Clear ledger entries for a user.

    Unlike record()/query_user_log(), DB failures here are NOT swallowed:
    the caller (privacy clear endpoint) must surface a 500 rather than report
    a successful wipe that never happened.
    """
    pool = await _get_pool()
    # ponytail: a configured DATABASE_URL with no available pool is an error —
    # deleting only the in-memory buffer would report a wiped ledger while the
    # persisted rows survive. Raise so the caller surfaces a 500 instead of a
    # false success. The in-memory clear path is used only when no database is
    # configured at all (pool is None because DATABASE_URL is unset/asyncpg
    # missing), which means nothing was ever persisted.
    if pool is None:
        if os.getenv("DATABASE_URL"):
            raise RuntimeError(
                "DATABASE_URL is configured but the asyncpg pool is unavailable; "
                "cannot confirm ledger wipe for user"
            )
        _in_memory_logs.pop(user_id, None)
        return
    async with pool.acquire() as conn:
        await conn.execute("DELETE FROM public.privacy_audit_log WHERE user_id = $1", uuid_lib.UUID(user_id))
    _in_memory_logs.pop(user_id, None)  # ponytail: only evict the buffer after DB delete succeeds


# ---------------------------------------------------------------------------
# Module-level singleton for import convenience
# ---------------------------------------------------------------------------
class _Ledger:
    """Thin wrapper so callers can do `from app.services.privacy_ledger import ledger`."""

    async def record(self, **kwargs: Any) -> None:
        await record(**kwargs)

    async def query_user_log(self, user_id: str, limit: int = 50) -> list:
        return await query_user_log(user_id, limit)

    async def clear_user_log(self, user_id: str) -> None:
        await clear_user_log(user_id)


ledger = _Ledger()
