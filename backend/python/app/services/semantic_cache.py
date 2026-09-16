"""L2 Semantic Cache — embedding-based cosine-similarity cache tier.

Skill pattern: Chapter 2, §3.2.3 — Four-Tiered Caching Hierarchy, Level 2.

Design:
  The L1 exact-match cache (llm_cache.py) handles SHA256-identical prompts.
  This L2 layer handles *semantically equivalent* prompts that differ in surface
  phrasing but share intent (e.g. "Tell me about Python" vs "Explain Python").

  Lookup embeds the incoming prompt with the same BAAI/bge-small-en-v1.5 model
  used by hybrid_search.py, then scans recent cache entries by cosine similarity.
  If any stored embedding scores >= SIMILARITY_THRESHOLD (default 0.95), the
  cached response is returned without touching the LLM provider.

  Storage: Redis HASH keys  tayari:semcache:<sha256-of-embedding>
           Redis SET         tayari:semcache:index  (all active cache keys)
  TTL: configurable via SEMANTIC_CACHE_TTL_SECONDS (default 3600).

  ponytail: we store the *embedding vector as JSON* in Redis rather than using
  RediSearch vector indexing so this works on plain Redis 6/7 without the Search
  module.  The index scan is O(N) over active entries, which is acceptable
  because the L2 entry count is bounded by TTL expiry and we only reach L2 on
  L1 misses (the hot path).  For deployments with RediSearch the upgrade path
  is straightforward: replace the index scan with a KNN query.
"""
from __future__ import annotations

import hashlib
import json
import logging
import math
import os
import time
from dataclasses import dataclass
from typing import Optional

logger = logging.getLogger(__name__)

# ponytail: threshold tuned conservatively — 0.95 gives near-zero false-positive
# rate on bge-small-en-v1.5 (384 dims), allowing meaningful phrasing variations
# while keeping semantic equivalence strict enough for factual AI responses.
SIMILARITY_THRESHOLD: float = float(os.getenv("SEMANTIC_CACHE_THRESHOLD", "0.95"))
SEMANTIC_CACHE_TTL_SECONDS: int = int(os.getenv("SEMANTIC_CACHE_TTL_SECONDS", "3600"))
SEMANTIC_CACHE_MAX_SCAN: int = int(os.getenv("SEMANTIC_CACHE_MAX_SCAN", "200"))

_HASH_PREFIX = "tayari:semcache:"
_INDEX_KEY = "tayari:semcache:index"


# ---------------------------------------------------------------------------
# Internal helpers
# ---------------------------------------------------------------------------

def _redis_url() -> str:
    try:
        from app.config import settings
        if settings and getattr(settings, "redis_url", None):
            return settings.redis_url
    except Exception:
        pass
    return os.getenv("REDIS_URL", "redis://redis:6379/0")


def _get_client():
    """Return an async Redis client or None if unavailable."""
    try:
        from redis.asyncio import Redis
        return Redis.from_url(_redis_url(), decode_responses=True)
    except Exception as exc:
        logger.debug("semantic_cache: redis client unavailable: %s", exc)
        return None


def _embedding_key(embedding: list[float]) -> str:
    """Stable Redis key derived from the vector bytes (first 32 floats gives enough precision)."""
    # ponytail: we only hash the first 32 dimensions as an index key, not the
    # full 384-float vector — this is purely for key naming; the full vector is
    # stored in the hash and used for the cosine comparison at lookup time.
    sig = json.dumps([round(v, 5) for v in embedding[:32]], separators=(",", ":"))
    digest = hashlib.sha256(sig.encode()).hexdigest()[:24]
    return f"{_HASH_PREFIX}{digest}"


def _cosine(a: list[float], b: list[float]) -> float:
    """Pure-Python cosine similarity (no numpy required)."""
    dot = sum(x * y for x, y in zip(a, b))
    na = math.sqrt(sum(x * x for x in a))
    nb = math.sqrt(sum(y * y for y in b))
    if na == 0.0 or nb == 0.0:
        return 0.0
    return dot / (na * nb)


# ---------------------------------------------------------------------------
# Public API
# ---------------------------------------------------------------------------

@dataclass
class SemanticCacheHit:
    response: str
    similarity: float
    cache_key: str


async def lookup(prompt_embedding: list[float]) -> Optional[SemanticCacheHit]:
    """Search L2 cache for a semantically equivalent cached response.

    Returns a SemanticCacheHit if cosine similarity >= SIMILARITY_THRESHOLD,
    otherwise None (caller should proceed to L4 LLM inference).

    ponytail: gracefully returns None on any Redis error so a cache miss never
    blocks an LLM call — the cache is a latency optimisation, not a hard gate.
    """
    client = _get_client()
    if client is None:
        return None
    try:
        # Collect up to SEMANTIC_CACHE_MAX_SCAN active keys from the index SET
        # (Redis SRANDMEMBER is O(count) and avoids a full SCAN).
        candidate_keys: list[str] = await client.srandmember(  # type: ignore[attr-defined]
            _INDEX_KEY, count=SEMANTIC_CACHE_MAX_SCAN
        )
        if not candidate_keys:
            return None

        best_sim = 0.0
        best_key: Optional[str] = None
        best_response: Optional[str] = None

        now = time.time()
        for key in candidate_keys:
            entry_raw: Optional[str] = await client.hget(key, "data")  # type: ignore[attr-defined]
            if not entry_raw:
                # Entry expired or evicted; clean up the index
                await client.srem(_INDEX_KEY, key)  # type: ignore[attr-defined]
                continue
            try:
                entry = json.loads(entry_raw)
                # Honour TTL stored inside the hash (Redis TTL on HASH is on the key itself)
                if entry.get("expires_at", now + 1) < now:
                    await client.delete(key)  # type: ignore[attr-defined]
                    await client.srem(_INDEX_KEY, key)  # type: ignore[attr-defined]
                    continue
                stored_vec: list[float] = entry["embedding"]
                sim = _cosine(prompt_embedding, stored_vec)
                if sim > best_sim:
                    best_sim = sim
                    best_key = key
                    best_response = entry["response"]
            except (KeyError, ValueError, json.JSONDecodeError):
                continue

        if best_sim >= SIMILARITY_THRESHOLD and best_key and best_response:
            logger.info(
                "semantic_cache: L2 hit (sim=%.4f >= %.2f) key=%s",
                best_sim, SIMILARITY_THRESHOLD, best_key,
            )
            return SemanticCacheHit(
                response=best_response,
                similarity=best_sim,
                cache_key=best_key,
            )
        return None
    except Exception as exc:
        logger.debug("semantic_cache: lookup error (failing open): %s", exc)
        return None
    finally:
        try:
            await client.aclose()
        except Exception:
            pass


async def store(
    prompt_embedding: list[float],
    response: str,
    ttl: int = SEMANTIC_CACHE_TTL_SECONDS,
) -> bool:
    """Persist a (embedding, response) pair to the L2 semantic cache.

    Returns True on success, False on any Redis error.
    """
    client = _get_client()
    if client is None:
        return False
    try:
        key = _embedding_key(prompt_embedding)
        expires_at = time.time() + ttl
        payload = json.dumps({
            "embedding": [round(v, 6) for v in prompt_embedding],
            "response": response,
            "expires_at": expires_at,
        })
        await client.hset(key, "data", payload)  # type: ignore[attr-defined]
        await client.expire(key, ttl)  # type: ignore[attr-defined]
        await client.sadd(_INDEX_KEY, key)  # type: ignore[attr-defined]
        await client.expire(_INDEX_KEY, ttl + 60)  # slightly longer than entries
        logger.debug("semantic_cache: stored key=%s ttl=%ds", key, ttl)
        return True
    except Exception as exc:
        logger.debug("semantic_cache: store error (failing open): %s", exc)
        return False
    finally:
        try:
            await client.aclose()
        except Exception:
            pass


async def get_embedding(text: str) -> Optional[list[float]]:
    """Embed text using the local BAAI/bge-small-en-v1.5 model.

    Returns None if fastembed is unavailable — callers must skip L2 gracefully.
    """
    try:
        from app.services.embedding_service import embed_texts
        vecs = embed_texts([text])
        if vecs and vecs[0]:
            return list(vecs[0])
    except Exception as exc:
        logger.debug("semantic_cache: embedding unavailable: %s", exc)
    return None
