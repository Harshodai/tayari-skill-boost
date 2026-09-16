from __future__ import annotations

import hashlib
import json
import logging
import os

logger = logging.getLogger(__name__)

try:
    from app.services.prompt_registry import get_prompt as _get_prompt

    OPTIMIZER_PROMPT_VERSION, _ = _get_prompt("optimizer.generate")
except Exception:
    # ponytail: registry is canonical; static fallback keeps cache keying alive if it can't load.
    OPTIMIZER_PROMPT_VERSION = "1.0.0"
ATS_CACHE_TTL_SECONDS = 3600
OPTIMIZER_CACHE_TTL_SECONDS = 3600


def _redis_url() -> str:
    try:
        from app.config import settings
        if settings and getattr(settings, "redis_url", None):
            return settings.redis_url
    except Exception:
        pass
    return os.getenv("REDIS_URL", "redis://redis:6379/0")


def get_redis_client():
    try:
        from redis.asyncio import Redis

        return Redis.from_url(_redis_url(), decode_responses=True)
    except Exception as exc:
        logger.warning("llm_cache: redis client unavailable: %s", exc)
        return None


async def _close_client(client) -> None:
    try:
        if client is not None and hasattr(client, "aclose"):
            await client.aclose()
    except Exception as exc:
        logger.warning("llm_cache: redis close failed: %s", exc)


def _material(parts: list[str]) -> bytes:
    return "\x00".join(parts).encode("utf-8")


def build_llm_cache_key(
    prompt: str = "",
    payload: dict | None = None,
    model: str = "default",
    temperature: float = 0.0,
    **kwargs,
) -> str:
    # Handle positional invocation where order is (model, temperature, prompt, payload)
    if isinstance(payload, (int, float)) and isinstance(model, str):
        actual_model = prompt
        actual_temp = payload
        actual_prompt = model
        actual_payload = temperature if isinstance(temperature, dict) else kwargs.get("payload", {})
        model, temperature, prompt, payload = actual_model, actual_temp, actual_prompt, actual_payload

    if payload is None:
        payload = {}
    elif not isinstance(payload, dict):
        try:
            payload = dict(payload)
        except Exception:
            payload = {"data": payload}

    cache_key_input = f"{model}:{temperature}:{prompt}:{json.dumps(payload, sort_keys=True)}"
    digest = hashlib.sha256(cache_key_input.encode("utf-8")).hexdigest()
    return f"tayari:llm:{digest}"


def build_optimizer_cache_key(
    resume_text: str,
    jd_text: str | None,
    prompt_version: str = OPTIMIZER_PROMPT_VERSION,
    target_role: str | None = None,
    job_label: str | None = None,
    custom_instructions: str | None = None,
    transition: dict | None = None,
    model: str | None = None,
    temperature: float | None = None,
) -> str:
    # ponytail: transition dict is JSON-canonicalized (sorted keys) so key order never causes a false miss.
    try:
        transition_s = json.dumps(transition, sort_keys=True, default=str) if transition else ""
    except Exception:
        transition_s = str(transition or "")
    parts = [
        resume_text or "",
        jd_text or "",
        prompt_version or "",
        target_role or "",
        job_label or "",
        custom_instructions or "",
        transition_s,
    ]
    if model is not None:
        parts.append(f"model:{model}")
    if temperature is not None:
        parts.append(f"temp:{temperature}")
    digest = hashlib.sha256(_material(parts)).hexdigest()
    # ponytail: prompt_version in the prefix namespaces keys AND in the hash invalidates content on prompt change.
    return f"tayari:opt:{prompt_version}:{digest}"


def build_ats_cache_key(
    resume_text: str,
    jd_text: str | None,
    prompt_version: str = OPTIMIZER_PROMPT_VERSION,
    model: str | None = None,
    temperature: float | None = None,
) -> str:
    parts = [resume_text or "", jd_text or "", prompt_version or ""]
    if model is not None:
        parts.append(f"model:{model}")
    if temperature is not None:
        parts.append(f"temp:{temperature}")
    digest = hashlib.sha256(_material(parts)).hexdigest()
    return f"tayari:ats:{prompt_version}:{digest}"


async def get_optimizer_result(client, key: str) -> dict | None:
    # ponytail: fail-open by design — cache is a speedup, never a correctness gate.
    if client is None or not key:
        return None
    try:
        raw = await client.get(key)
    except Exception as exc:
        logger.warning("llm_cache: get failed: %s", exc)
        return None
    if not raw:
        return None
    try:
        value = json.loads(raw)
    except Exception:
        return None
    return value if isinstance(value, dict) else None


async def set_optimizer_result(client, key: str, value: dict, ttl: int = OPTIMIZER_CACHE_TTL_SECONDS) -> bool:
    if client is None or not key or not isinstance(value, dict):
        return False
    try:
        payload = json.dumps(value, default=str)
    except Exception as exc:
        logger.warning("llm_cache: serialize failed: %s", exc)
        return False
    try:
        await client.set(key, payload, ex=ttl)
        return True
    except Exception as exc:
        logger.warning("llm_cache: set failed: %s", exc)
        return False


# ---------------------------------------------------------------------------
# Unified 4-Tier Cache Entry Point (Chapter 2, §3.2.3)
#
# L1 — Exact-match SHA256 hash (this module: build_llm_cache_key)
# L2 — Semantic cosine-similarity (semantic_cache.lookup)
# L3 — Request collapsing for in-flight duplicates (coalesce_cache)
# L4 — Live LLM inference (the passed coro_factory)
# ---------------------------------------------------------------------------

async def get_llm_response_cached(
    prompt: str,
    model: str,
    temperature: float,
    coro_factory,
    user_id: str | None = None,
    ttl: int = ATS_CACHE_TTL_SECONDS,
) -> str:
    """Unified 4-tier cache wrapper for llm_complete() calls.

    Args:
        prompt:       The user-facing prompt string (used for L1/L2 keys).
        model:        LLM model name (included in L1 cache key).
        temperature:  Sampling temperature (included in L1 cache key).
        coro_factory: Zero-argument async callable that calls llm_complete().
        user_id:      Optional user ID for budget tracking.
        ttl:          Redis TTL in seconds for L1 and L2 writes.

    Returns:
        The LLM response string, sourced from the highest-tier cache hit.

    ponytail: every cache tier is fail-open.  A Redis outage drops us to L4
    (live LLM) rather than raising an error — the cache is a latency/cost
    optimisation, not a correctness gate.
    """
    # L1 — Exact-match lookup
    l1_key = build_llm_cache_key(prompt=prompt, model=model, temperature=temperature)
    client = get_redis_client()
    if client is not None:
        try:
            cached_raw = await client.get(l1_key)
            if cached_raw:
                logger.info("llm_cache: L1 exact hit key=%s", l1_key[:20])
                return str(cached_raw)
        except Exception as exc:
            logger.debug("llm_cache: L1 get error (failing open): %s", exc)
        finally:
            try:
                await _close_client(client)
            except Exception:
                pass

    # L2 — Semantic similarity lookup
    try:
        from app.services.semantic_cache import get_embedding, lookup as sem_lookup, store as sem_store
        embedding = await get_embedding(prompt)
        if embedding is not None:
            hit = await sem_lookup(embedding)
            if hit is not None:
                logger.info("llm_cache: L2 semantic hit sim=%.4f", hit.similarity)
                return hit.response
    except Exception as exc:
        logger.debug("llm_cache: L2 lookup error (failing open): %s", exc)

    # L3 — Coalesce / request collapsing
    async def _execute() -> str:
        result = await coro_factory()

        # Write back to L1
        l1_client = get_redis_client()
        if l1_client is not None:
            try:
                await l1_client.set(l1_key, result, ex=ttl)
            except Exception as exc:
                logger.debug("llm_cache: L1 write-back error: %s", exc)
            finally:
                try:
                    await _close_client(l1_client)
                except Exception:
                    pass

        # Write back to L2
        try:
            if embedding is not None:
                await sem_store(embedding, result, ttl=ttl)
        except Exception as exc:
            logger.debug("llm_cache: L2 write-back error: %s", exc)

        return result

    try:
        from app.services.coalesce_cache import coalesce_cache
        logger.debug("llm_cache: L3 coalesce execute key=%s", l1_key[:20])
        return await coalesce_cache.get_or_execute(l1_key, _execute)
    except Exception as exc:
        logger.debug("llm_cache: L3 coalesce error, falling through to L4: %s", exc)

    # L4 — Direct LLM call (final fallback)
    logger.debug("llm_cache: L4 direct LLM call key=%s", l1_key[:20])
    return await coro_factory()
