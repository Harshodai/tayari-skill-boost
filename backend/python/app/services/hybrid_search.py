"""
Zero-SaaS Native Hybrid Search Engine for PostgreSQL & Memory — Tayari AI Engine.

Inspired by Claude-Mem's hybrid BM25 + Vector ranking architecture:
- Lexical Search: PostgreSQL tsvector (English dictionary) + GIN indexing (BM25 keyword match)
- Semantic Search: PostgreSQL pgvector (HNSW cosine distance)
- Fusion: Reciprocal Rank Fusion (RRF) with configurable smoothing constant k=60
- Zero External SaaS: No Pinecone, No Chroma, No Milvus. 100% local-first and self-hosted compatible.
"""
from __future__ import annotations

import logging
from dataclasses import dataclass
from typing import Any, Dict, List, Optional, Sequence

logger = logging.getLogger(__name__)

DEFAULT_RRF_K = 60
DEFAULT_LEXICAL_WEIGHT = 1.0
DEFAULT_VECTOR_WEIGHT = 1.0


@dataclass(frozen=True)
class HybridSearchResult:
    item_id: str
    rrf_score: float
    lexical_rank: Optional[int]
    vector_rank: Optional[int]
    payload: Dict[str, Any]


def calculate_rrf_score(
    lexical_rank: Optional[int],
    vector_rank: Optional[int],
    k: int = DEFAULT_RRF_K,
    weight_lexical: float = DEFAULT_LEXICAL_WEIGHT,
    weight_vector: float = DEFAULT_VECTOR_WEIGHT,
) -> float:
    """
    Computes Reciprocal Rank Fusion score:
    RRF(d) = sum( weight_m / (k + rank_m(d)) )
    Ranks are 1-indexed (1 is best).
    """
    score = 0.0
    if lexical_rank is not None and lexical_rank > 0:
        score += weight_lexical / (k + lexical_rank)
    if vector_rank is not None and vector_rank > 0:
        score += weight_vector / (k + vector_rank)
    return score


def reciprocal_rank_fusion(
    lexical_results: Sequence[Dict[str, Any]],
    vector_results: Sequence[Dict[str, Any]],
    k: int = DEFAULT_RRF_K,
    weight_lexical: float = DEFAULT_LEXICAL_WEIGHT,
    weight_vector: float = DEFAULT_VECTOR_WEIGHT,
    id_field: str = "id",
    limit: int = 20,
) -> List[HybridSearchResult]:
    """
    Blends lexical and vector result sets using Reciprocal Rank Fusion (RRF).
    Pure, deterministic, non-blocking in-memory fusion.
    """
    ranks_lexical: Dict[str, int] = {}
    items: Dict[str, Dict[str, Any]] = {}

    for rank, item in enumerate(lexical_results, start=1):
        item_id = str(item.get(id_field, ""))
        if not item_id:
            continue
        ranks_lexical[item_id] = rank
        items[item_id] = item

    ranks_vector: Dict[str, int] = {}
    for rank, item in enumerate(vector_results, start=1):
        item_id = str(item.get(id_field, ""))
        if not item_id:
            continue
        ranks_vector[item_id] = rank
        if item_id not in items:
            items[item_id] = item

    fused_results: List[HybridSearchResult] = []
    for item_id, payload in items.items():
        l_rank = ranks_lexical.get(item_id)
        v_rank = ranks_vector.get(item_id)
        score = calculate_rrf_score(
            lexical_rank=l_rank,
            vector_rank=v_rank,
            k=k,
            weight_lexical=weight_lexical,
            weight_vector=weight_vector,
        )
        fused_results.append(
            HybridSearchResult(
                item_id=item_id,
                rrf_score=score,
                lexical_rank=l_rank,
                vector_rank=v_rank,
                payload=payload,
            )
        )

    fused_results.sort(key=lambda r: r.rrf_score, reverse=True)
    return fused_results[:limit]


def build_postgres_hybrid_search_query(
    table_name: str = "job_postings",
    vector_column: str = "embedding",
    tsvector_column: str = "search_vector",
    k: int = DEFAULT_RRF_K,
    extra_filter: str = "is_active = true",
    limit: int = 20,
) -> str:
    """
    Generates a high-performance PostgreSQL CTE query combining pgvector and tsvector
    via SQL Reciprocal Rank Fusion.
    Parameters:
      $1: vector embedding (e.g. '[0.123, ...]')
      $2: text search query string
      $3: limit integer
    """
    where_clause = f"AND {extra_filter}" if extra_filter else ""

    return f"""
WITH vector_matches AS (
    SELECT id, ROW_NUMBER() OVER (ORDER BY {vector_column} <=> $1::vector) AS v_rank
    FROM {table_name}
    WHERE {vector_column} IS NOT NULL {where_clause}
    LIMIT 50
),
fts_matches AS (
    SELECT id, ROW_NUMBER() OVER (ORDER BY ts_rank({tsvector_column}, plainto_tsquery('english', $2)) DESC) AS fts_rank
    FROM {table_name}
    WHERE {tsvector_column} @@ plainto_tsquery('english', $2) {where_clause}
    LIMIT 50
)
SELECT
    p.id,
    p.title,
    p.company,
    p.location,
    p.description,
    v.v_rank,
    f.fts_rank,
    (COALESCE(1.0 / ({k} + v.v_rank), 0.0) + COALESCE(1.0 / ({k} + f.fts_rank), 0.0)) AS rrf_score
FROM {table_name} p
LEFT JOIN vector_matches v ON p.id = v.id
LEFT JOIN fts_matches f ON p.id = f.id
WHERE (v.id IS NOT NULL OR f.id IS NOT NULL) {where_clause}
ORDER BY rrf_score DESC
LIMIT $3;
""".strip()
