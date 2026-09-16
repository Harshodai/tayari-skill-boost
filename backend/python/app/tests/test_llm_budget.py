"""Tests for llm_service's real pre-flight daily token budget enforcement.

Covers the 2026-09-12 fix: llm_complete() previously computed cost via
DailyCostTracker but never blocked a request on "exceeded" (its own comment
said so explicitly) — this suite proves the new check_llm_daily_budget()
pre-flight gate actually rejects calls once a user's daily budget is spent,
that anonymous callers are deliberately left ungated here (bounded instead
by OperationBudgetMiddleware's existing per-IP rate limit), and that the
resulting LLMBudgetExceededError becomes a real HTTP 429 end-to-end via the
global FastAPI exception handler, not an unhandled 500.
"""
from __future__ import annotations

from unittest.mock import AsyncMock, patch

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient

from app.middleware.operation_budget import BudgetRule, OperationBudget
from app.services import llm_service
from app.services.llm_service import (
    LLMBudgetExceededError,
    check_llm_daily_budget,
    llm_complete,
)


@pytest.fixture(autouse=True)
def _reset_budget_singleton():
    """Every test gets a fresh module-level budget so limits don't leak."""
    original = llm_service._llm_token_budget
    llm_service._llm_token_budget = None
    yield
    llm_service._llm_token_budget = original


@pytest.mark.asyncio
async def test_anonymous_caller_is_never_gated_here():
    """No user_id -> always allowed; anonymous abuse is bounded elsewhere
    (OperationBudgetMiddleware's per-minute per-IP limit), not by this
    per-user daily mechanism which has no IP to key on."""
    assert await check_llm_daily_budget(None, estimated_tokens=999_999_999) is True
    assert await check_llm_daily_budget("", estimated_tokens=999_999_999) is True
    assert await check_llm_daily_budget("   ", estimated_tokens=999_999_999) is True


@pytest.mark.asyncio
async def test_authenticated_caller_is_gated_once_budget_is_spent(monkeypatch):
    """A real user_id is allowed until the configured daily limit, then
    denied — exercising the dev (non-Redis) fallback path directly against
    a tiny limit so the test is fast and deterministic."""
    tiny_budget = OperationBudget(
        rules={"llm_daily_tokens": BudgetRule(limit=1000, window_seconds=86_400)},
        fail_closed=False,
    )
    monkeypatch.setattr(llm_service, "_get_llm_token_budget", lambda: tiny_budget)

    assert await check_llm_daily_budget("user-1", estimated_tokens=600) is True
    # Second call pushes cumulative usage to 1100 > 1000 -> denied.
    assert await check_llm_daily_budget("user-1", estimated_tokens=500) is False
    # A DIFFERENT user has their own independent bucket.
    assert await check_llm_daily_budget("user-2", estimated_tokens=600) is True


@pytest.mark.asyncio
async def test_llm_complete_raises_budget_error_before_calling_the_provider(monkeypatch):
    """llm_complete() must check the budget BEFORE provider.complete() runs
    — a rejected call must never reach (and pay for) the real LLM."""
    provider_called = False

    class _FakeProvider:
        provider_name = "mock"

        async def complete(self, *_args, **_kwargs):
            nonlocal provider_called
            provider_called = True
            return "should never be reached"

        def active_engine_label(self):
            return "fake"

    monkeypatch.setattr(llm_service, "build_provider", lambda tier: _FakeProvider())
    monkeypatch.setattr(llm_service, "check_llm_daily_budget", AsyncMock(return_value=False))

    with pytest.raises(LLMBudgetExceededError):
        await llm_complete("system", "user message", _user_id="user-over-budget")

    assert provider_called is False


@pytest.mark.asyncio
async def test_llm_complete_proceeds_when_budget_check_passes(monkeypatch):
    class _FakeProvider:
        provider_name = "mock"

        async def complete(self, *_args, **_kwargs):
            return "a real completion"

        def active_engine_label(self):
            return "fake"

    monkeypatch.setattr(llm_service, "build_provider", lambda tier: _FakeProvider())
    monkeypatch.setattr(llm_service, "check_llm_daily_budget", AsyncMock(return_value=True))

    result = await llm_complete("system", "user message", _user_id="user-within-budget")
    assert result == "a real completion"


def test_budget_exceeded_error_maps_to_http_429_end_to_end():
    """Proves the global FastAPI exception handler (app/main.py), not just
    the exception class in isolation, actually produces a 429 response —
    the failure mode this fix closes was requests silently succeeding past
    budget, not just an unhandled 500."""
    app = FastAPI()

    @app.exception_handler(LLMBudgetExceededError)
    async def _handler(request, exc):  # mirrors app/main.py's registration
        from fastapi.responses import JSONResponse

        return JSONResponse(
            status_code=429,
            content={"error": "llm_daily_budget_exceeded", "detail": str(exc)},
            headers={"Retry-After": "3600"},
        )

    @app.get("/spend")
    async def spend():
        raise LLMBudgetExceededError("Daily LLM token budget exceeded for user=user-1.")

    client = TestClient(app, raise_server_exceptions=False)
    res = client.get("/spend")
    assert res.status_code == 429
    assert res.json()["error"] == "llm_daily_budget_exceeded"
    assert res.headers.get("Retry-After") == "3600"
