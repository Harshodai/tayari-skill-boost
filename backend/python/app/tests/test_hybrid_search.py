"""
Unit tests for Native Zero-SaaS Hybrid Search Engine and Reciprocal Rank Fusion.
"""
import pytest
from app.services.hybrid_search import (
    calculate_rrf_score,
    reciprocal_rank_fusion,
    build_postgres_hybrid_search_query,
    DEFAULT_RRF_K,
)


class TestHybridSearchRRF:
    def test_calculate_rrf_score_single_modality(self):
        # Lexical rank 1 only (1 / 61 = 0.01639)
        score_lex = calculate_rrf_score(lexical_rank=1, vector_rank=None, k=60)
        assert pytest.approx(score_lex, rel=1e-3) == 1.0 / 61

        # Vector rank 1 only (1 / 61 = 0.01639)
        score_vec = calculate_rrf_score(lexical_rank=None, vector_rank=1, k=60)
        assert pytest.approx(score_vec, rel=1e-3) == 1.0 / 61

    def test_calculate_rrf_score_dual_modality(self):
        # When an item matches BOTH lexical rank 1 and vector rank 1:
        # Score = 1 / 61 + 1 / 61 = 2 / 61 = ~0.03278
        score_dual = calculate_rrf_score(lexical_rank=1, vector_rank=1, k=60)
        assert pytest.approx(score_dual, rel=1e-3) == 2.0 / 61
        assert score_dual > calculate_rrf_score(lexical_rank=1, vector_rank=None, k=60)

    def test_reciprocal_rank_fusion_blending(self):
        # Lexical top 3: job-1, job-2, job-3
        lexical = [
            {"id": "job-1", "title": "Senior Go Engineer"},
            {"id": "job-2", "title": "Backend Python Developer"},
            {"id": "job-3", "title": "Data Platform Architect"},
        ]

        # Vector top 3: job-2 (matches both!), job-4 (vector only), job-1 (matches both!)
        vector = [
            {"id": "job-2", "title": "Backend Python Developer"},
            {"id": "job-4", "title": "Machine Learning Engineer"},
            {"id": "job-1", "title": "Senior Go Engineer"},
        ]

        fused = reciprocal_rank_fusion(lexical, vector, k=60, limit=10)

        assert len(fused) == 4
        # job-2 is lexical #2 and vector #1 -> score: (1/62) + (1/61) = 0.016129 + 0.016393 = 0.03252
        # job-1 is lexical #1 and vector #3 -> score: (1/61) + (1/63) = 0.016393 + 0.015873 = 0.03226
        # Both job-2 and job-1 must beat single-modality matches job-3 and job-4!
        top_two_ids = [fused[0].item_id, fused[1].item_id]
        assert "job-2" in top_two_ids
        assert "job-1" in top_two_ids

        # Verify job-2 and job-1 have both ranks recorded
        assert fused[0].lexical_rank is not None
        assert fused[0].vector_rank is not None

    def test_reciprocal_rank_fusion_empty_inputs(self):
        assert reciprocal_rank_fusion([], []) == []

        single_lex = [{"id": "item-1", "title": "DevOps"}]
        res = reciprocal_rank_fusion(single_lex, [])
        assert len(res) == 1
        assert res[0].item_id == "item-1"
        assert res[0].lexical_rank == 1
        assert res[0].vector_rank is None

    def test_build_postgres_hybrid_search_query(self):
        sql = build_postgres_hybrid_search_query(
            table_name="job_postings",
            vector_column="embedding",
            tsvector_column="search_vector",
            k=60,
            extra_filter="is_active = true",
            limit=25,
        )

        assert "WITH vector_matches AS (" in sql
        assert "<=> $1::vector" in sql
        assert "fts_matches AS (" in sql
        assert "plainto_tsquery('english', $2)" in sql
        assert "COALESCE(1.0 / (60 + v.v_rank), 0.0)" in sql
        assert "ORDER BY rrf_score DESC" in sql
        assert "LIMIT $3" in sql
