"""Small, bounded operation quotas for expensive AI service routes."""
from __future__ import annotations

import asyncio
import os
import time
from collections import OrderedDict
from dataclasses import dataclass
from typing import Callable

from starlette.responses import JSONResponse

from app.telemetry import metrics


@dataclass(frozen=True)
class BudgetRule:
    limit: int
    window_seconds: int


DEFAULT_RULES = {
    "public_ats_scan": BudgetRule(30, 60),
    "job_import": BudgetRule(20, 60),
    "ai_generation": BudgetRule(20, 60),
    "browser_automation": BudgetRule(4, 60),
    "autopilot_start": BudgetRule(2, 3600),
}


class OperationBudgetUnavailable(RuntimeError):
    """Raised when a required shared quota backend cannot be reached."""


class OperationBudget:
    """Shared Redis counter with a bounded process-local development fallback."""

    def __init__(
        self,
        rules: dict[str, BudgetRule] | None = None,
        max_keys: int = 10_000,
        redis_url: str | None = None,
        redis_client=None,
        fail_closed: bool | None = None,
    ):
        self.rules = rules or DEFAULT_RULES
        self.max_keys = max(100, max_keys)
        self._events: OrderedDict[tuple[str, str], list[float]] = OrderedDict()
        self._amount_totals: OrderedDict[tuple[str, str, int], int] = OrderedDict()
        self._lock = asyncio.Lock()
        self._redis = redis_client
        if self._redis is None and redis_url:
            try:
                from redis.asyncio import Redis

                self._redis = Redis.from_url(redis_url, decode_responses=True)
            except Exception as exc:  # pragma: no cover - dependency is in production image
                if fail_closed or os.getenv("ENV", "development").lower() == "production":
                    raise OperationBudgetUnavailable("Redis quota backend unavailable") from exc
        self.fail_closed = (
            fail_closed
            if fail_closed is not None
            else os.getenv("ENV", "development").lower() == "production"
        )

    async def consume(self, operation: str, identity: str, now: float | None = None) -> bool:
        return await self.consume_amount(operation, identity, 1, now=now)

    async def consume_amount(
        self, operation: str, identity: str, amount: int, now: float | None = None
    ) -> bool:
        """Consume `amount` units against `operation`'s rule for `identity`.

        `consume()` is the amount=1 case (request-count quotas like
        ai_generation's 20/60s). This general form also backs variable-size
        consumption — e.g. a token budget where one LLM call can consume
        hundreds or thousands of units at once, not just one request.
        """
        rule = self.rules.get(operation)
        if rule is None:
            return True
        current = now if now is not None else time.time()
        if self.fail_closed and self._redis is None:
            raise OperationBudgetUnavailable("Redis quota backend unavailable")
        if self._redis is not None:
            bucket = int(current // rule.window_seconds)
            key = f"tayari:op-budget:{operation}:{identity}:{bucket}"
            try:
                pipe = self._redis.pipeline(transaction=True)
                pipe.incrby(key, amount)
                pipe.expire(key, rule.window_seconds + 1)
                count, _ = await pipe.execute()
                return int(count) <= rule.limit
            except Exception as exc:
                if self.fail_closed:
                    raise OperationBudgetUnavailable("Redis quota backend unavailable") from exc

        if amount == 1:
            # Original sliding-window fallback, unchanged, for request-count
            # quotas (ai_generation, browser_automation, ...) already relying
            # on this exact eviction behavior.
            key = (operation, identity)
            async with self._lock:
                events = self._events.setdefault(key, [])
                cutoff = current - rule.window_seconds
                events[:] = [stamp for stamp in events if stamp > cutoff]
                if len(events) >= rule.limit:
                    self._events.move_to_end(key)
                    return False
                events.append(current)
                self._events.move_to_end(key)
                while len(self._events) > self.max_keys:
                    self._events.popitem(last=False)
                return True

        # Variable-amount fallback (e.g. a token budget where one call can
        # consume thousands of units): a per-fixed-window running total,
        # matching the Redis path's own bucketing, rather than one list entry
        # per unit — appending `amount` timestamps for a multi-thousand-token
        # call would be both wasteful and pointless, since token consumption
        # has no per-unit expiry semantics worth a sliding window for.
        bucket_key = (operation, identity, int(current // rule.window_seconds))
        async with self._lock:
            used = self._amount_totals.get(bucket_key, 0)
            if used + amount > rule.limit:
                return False
            self._amount_totals[bucket_key] = used + amount
            self._amount_totals.move_to_end(bucket_key)
            while len(self._amount_totals) > self.max_keys:
                self._amount_totals.popitem(last=False)
            return True


class OperationBudgetMiddleware:
    """Apply operation quotas before route parsing and expensive work."""

    _health_paths = frozenset({
        "/health",
        "/api/health",
        "/api/v1/health",
        "/healthz",
        "/readyz",
        "/metrics",
        "/metrics/prometheus",
        "/api/v1/metrics/prometheus",
    })

    def __init__(self, app, budget: OperationBudget | None = None):
        self.app = app
        self.budget = budget or OperationBudget()

    @staticmethod
    def _operation(path: str) -> str | None:
        if path == "/api/v1/ats/score":
            return "public_ats_scan"
        if path.endswith("/job-descriptions/import"):
            return "job_import"
        if "/browser/automation" in path:
            return "browser_automation"
        if path.endswith("/autopilot/run"):
            return "autopilot_start"
        if path.startswith("/api/v1/") and any(
            marker in path
            for marker in (
                "/strategic/",
                "/optimizer/",
                "/cover-letter/",
                "/communication/",
                "/interview/",
                "/one-shot/",
                "/resume",
                "/export/",
                "/hermes/",
                "/a2a/",
                "/computer/",
            )
        ):
            return "ai_generation"
        return None

    @staticmethod
    def _identity(scope) -> str:
        headers = {key.lower(): value for key, value in scope.get("headers", [])}
        user_id = headers.get(b"x-user-id", b"").decode("utf-8", "ignore").strip()
        client = scope.get("client") or ("unknown", 0)
        forwarded = headers.get(b"x-forwarded-for", b"").decode("utf-8", "ignore").split(",")[0].strip()
        real_ip = forwarded or headers.get(b"x-real-ip", b"").decode("utf-8", "ignore").strip() or str(client[0])
        return f"user:{user_id}" if user_id else f"anon:ip:{real_ip}"

    async def __call__(self, scope, receive, send):
        if scope.get("type") != "http" or scope.get("path") in self._health_paths:
            await self.app(scope, receive, send)
            return
        operation = self._operation(scope.get("path", ""))
        if operation is None:
            await self.app(scope, receive, send)
            return
        try:
            allowed = await self.budget.consume(operation, self._identity(scope))
        except OperationBudgetUnavailable:
            response = JSONResponse(
                {"detail": "operation quota backend unavailable"},
                status_code=503,
                headers={"Retry-After": "30"},
            )
            await response(scope, receive, send)
            return
        if not allowed:
            metrics.increment("budget_exceeded_total")
            response = JSONResponse(
                {"detail": f"{operation} quota exceeded"},
                status_code=429,
                headers={"Retry-After": str(self.budget.rules[operation].window_seconds)},
            )
            await response(scope, receive, send)
            return
        await self.app(scope, receive, send)
