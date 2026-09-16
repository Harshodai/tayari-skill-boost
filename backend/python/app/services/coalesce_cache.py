"""Coalesce Cache — asyncio request collapsing for identical in-flight LLM calls.

Skill pattern: Chapter 2, §3.2.3 — Level 3: Coalesce Caching.
Also referenced in: Chapter 6, §7.5 Failure Mode Analysis (Thundering Herd).

Design:
  When a spike of concurrent requests arrive for the same cache key (e.g. 500
  users load a dashboard simultaneously and all miss L1/L2), each request
  independently calls the LLM, burning 500× the cost and saturating provider
  rate limits.

  This module maintains a dict of  key → (_CoalesceEntry)  within a single
  asyncio event loop.  The *first* caller for a given key executes the
  coroutine factory.  All *subsequent* callers with the same key await an
  asyncio.Event and receive the broadcast result for free.

  ponytail: asyncio.Event is the correct primitive here — not asyncio.Lock.
  A Lock would serialize callers (only one runs at a time), while an Event
  lets ALL waiters wake immediately when the first caller finishes.  The
  result is stored in the entry before the event is set so waiters see it.

  ponytail: error propagation — if the executing coroutine raises, the
  exception is stored and re-raised in every waiter, so callers see the
  real error rather than a silent None.
"""
from __future__ import annotations

import asyncio
import logging
from dataclasses import dataclass, field
from typing import Any, Awaitable, Callable, Dict, Optional

logger = logging.getLogger(__name__)


# ---------------------------------------------------------------------------
# Internal state
# ---------------------------------------------------------------------------

@dataclass
class _CoalesceEntry:
    event: asyncio.Event = field(default_factory=asyncio.Event)
    result: Any = None
    error: Optional[BaseException] = None


# ponytail: module-level dict is safe because each running asyncio event loop
# has its own process context.  Celery workers each have their own event loop,
# so there is no cross-worker state leakage.
_in_flight: Dict[str, _CoalesceEntry] = {}
_lock = asyncio.Lock()


# ---------------------------------------------------------------------------
# Public API
# ---------------------------------------------------------------------------

class CoalesceCache:
    """Single-instance coalesce cache; import and use the module-level singleton."""

    async def get_or_execute(
        self,
        key: str,
        coro_factory: Callable[[], Awaitable[Any]],
    ) -> Any:
        """Execute coro_factory exactly once per key; broadcast result to all waiters.

        Args:
            key: Cache key — typically the same key used for L1/L2 lookup.
            coro_factory: Zero-argument async callable that performs the LLM call.

        Returns:
            The result of coro_factory, whether computed now or received via broadcast.

        Raises:
            Whatever coro_factory raises — re-raised identically in all waiters.
        """
        async with _lock:
            if key in _in_flight:
                # Waiter path — another coroutine is already executing
                entry = _in_flight[key]
                is_executor = False
            else:
                # Executor path — we are the first caller for this key
                entry = _CoalesceEntry()
                _in_flight[key] = entry
                is_executor = True

        if not is_executor:
            # Wait for the executor to finish, then return its result or re-raise
            waiters = getattr(entry, "_waiter_count", 0) + 1
            object.__setattr__(entry, "_waiter_count", waiters) if hasattr(entry, "_waiter_count") else None  # noqa
            logger.debug("coalesce_cache: key=%r waiting on in-flight request", key[:40])
            await entry.event.wait()
            if entry.error is not None:
                raise entry.error
            return entry.result

        # Executor path — run the coroutine and broadcast
        try:
            entry.result = await coro_factory()
            logger.debug("coalesce_cache: key=%r executed, broadcasting to waiters", key[:40])
        except BaseException as exc:
            entry.error = exc
            raise
        finally:
            # ponytail: set the event in the finally block so waiters are always
            # released even if the coroutine raises — prevents permanent hangs.
            entry.event.set()
            async with _lock:
                _in_flight.pop(key, None)

        return entry.result

    async def invalidate(self, key: str) -> None:
        """Force-evict a key from the in-flight registry (error recovery)."""
        async with _lock:
            entry = _in_flight.pop(key, None)
        if entry is not None:
            entry.error = RuntimeError(f"coalesce_cache: key={key!r} explicitly invalidated")
            entry.event.set()
            logger.warning("coalesce_cache: key=%r explicitly invalidated", key[:40])

    def in_flight_count(self) -> int:
        """Return the number of currently executing in-flight requests (for metrics)."""
        return len(_in_flight)


# Module-level singleton — import this in llm_cache.py and llm_service.py
coalesce_cache = CoalesceCache()
